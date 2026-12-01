package preset

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"go.k6.io/k6/js/modules"
)

// RootModule is the global module object type shared across all VUs in a test run.
type RootModule struct {
	mu          sync.Mutex
	targets     []string
	objects     []presetObject
	remaining   int
	ready       chan struct{}
	readyClosed bool
}

// Preset represents an instance of the module for every VU.
type Preset struct {
	vu   modules.VU
	root *RootModule
}

// SaveResult holds the number of saved targets and objects.
type SaveResult struct {
	Targets int
	Objects int
}

type presetObject struct {
	target string
	object string
}

type s3Object struct {
	Bucket string `json:"bucket"`
	Object string `json:"object"`
}

type s3Preset struct {
	Buckets []string   `json:"buckets"`
	Objects []s3Object `json:"objects"`
	ObjSize string     `json:"obj_size"`
}

type grpcObject struct {
	Container string `json:"container"`
	Object    string `json:"object"`
}

type grpcPreset struct {
	Containers []string     `json:"containers"`
	Objects    []grpcObject `json:"objects"`
	ObjSize    string       `json:"obj_size"`
}

// Ensure the interfaces are implemented correctly.
var (
	_ modules.Instance = &Preset{}
	_ modules.Module   = &RootModule{}
)

func init() {
	modules.Register("k6/x/neofs/preset", new(RootModule))
}

// NewModuleInstance implements the modules.Module interface and returns
// a new instance for each VU.
func (r *RootModule) NewModuleInstance(vu modules.VU) modules.Instance {
	return &Preset{vu: vu, root: r}
}

// Exports implements the modules.Instance interface and returns the exports
// of the JS module.
func (p *Preset) Exports() modules.Exports {
	return modules.Exports{Default: p}
}

// InitTargets prepares shared state for creating count targets before uploads start.
func (p *Preset) InitTargets(count int) error {
	if count < 0 {
		return fmt.Errorf("invalid target count %d: must be non-negative", count)
	}

	p.root.mu.Lock()
	defer p.root.mu.Unlock()

	if p.root.ready != nil && !p.root.readyClosed {
		close(p.root.ready)
	}

	p.root.targets = make([]string, 0, count)
	p.root.objects = nil
	p.root.remaining = count
	p.root.ready = make(chan struct{})
	p.root.readyClosed = false
	if count == 0 {
		close(p.root.ready)
		p.root.readyClosed = true
	}

	return nil
}

// SetTargets replaces the target list with pre-existing IDs and marks target setup complete.
func (p *Preset) SetTargets(ids []string) {
	p.root.mu.Lock()
	defer p.root.mu.Unlock()

	p.root.targets = make([]string, len(ids))
	copy(p.root.targets, ids)
	p.root.objects = nil
	p.root.remaining = 0
	if p.root.ready == nil {
		p.root.ready = make(chan struct{})
	}
	if !p.root.readyClosed {
		close(p.root.ready)
		p.root.readyClosed = true
	}
}

// AddTarget records a created bucket name or container ID.
func (p *Preset) AddTarget(id string) {
	p.root.mu.Lock()
	p.root.targets = append(p.root.targets, id)
	p.root.mu.Unlock()
}

// TargetDone marks one target creation attempt as finished and unblocks waiters once all finish.
func (p *Preset) TargetDone() {
	p.root.mu.Lock()
	defer p.root.mu.Unlock()

	if p.root.remaining > 0 {
		p.root.remaining--
		if p.root.remaining == 0 && p.root.ready != nil && !p.root.readyClosed {
			close(p.root.ready)
			p.root.readyClosed = true
		}
	}
}

// WaitTargets blocks until all scheduled target creations finish or the VU context is canceled.
func (p *Preset) WaitTargets() error {
	p.root.mu.Lock()
	ready := p.root.ready
	closed := p.root.readyClosed
	p.root.mu.Unlock()

	if ready == nil || closed {
		return nil
	}

	ctx := p.vu.Context()
	select {
	case <-ready:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Targets returns a snapshot of the recorded target IDs.
func (p *Preset) Targets() []string {
	p.root.mu.Lock()
	defer p.root.mu.Unlock()

	out := make([]string, len(p.root.targets))
	copy(out, p.root.targets)
	return out
}

// AddObject records an uploaded object for the given bucket or container.
func (p *Preset) AddObject(target, objectID string) {
	p.root.mu.Lock()
	p.root.objects = append(p.root.objects, presetObject{target: target, object: objectID})
	p.root.mu.Unlock()
}

// LoadTargets reads existing bucket names or container IDs from a preset JSON file.
func (p *Preset) LoadTargets(path, kind string) ([]string, error) {
	if path == "" {
		return nil, errors.New("preset path is empty")
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read preset file: %w", err)
	}

	switch kind {
	case "s3":
		var data s3Preset
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, fmt.Errorf("parse preset file %s: %w", path, err)
		}
		if data.Buckets == nil {
			return nil, fmt.Errorf("%s does not contain a 'buckets' array", path)
		}
		return data.Buckets, nil
	case "grpc":
		var data grpcPreset
		if err := json.Unmarshal(raw, &data); err != nil {
			return nil, fmt.Errorf("parse preset file %s: %w", path, err)
		}
		if data.Containers == nil {
			return nil, fmt.Errorf("%s does not contain a 'containers' array", path)
		}
		return data.Containers, nil
	default:
		return nil, fmt.Errorf("unsupported preset kind %q", kind)
	}
}

// Save writes the collected preset targets and objects to path in the JSON schema for kind ("s3" or "grpc").
func (p *Preset) Save(path, kind string, sizeKB int) (SaveResult, error) {
	if path == "" {
		return SaveResult{}, errors.New("output path is empty")
	}
	if sizeKB < 0 {
		return SaveResult{}, fmt.Errorf("invalid object size %d: must be non-negative", sizeKB)
	}

	p.root.mu.Lock()
	targets := make([]string, len(p.root.targets))
	copy(targets, p.root.targets)
	objects := make([]presetObject, len(p.root.objects))
	copy(objects, p.root.objects)
	p.root.mu.Unlock()

	sizeStr := fmt.Sprintf("%d Kb", sizeKB)

	var payload any
	switch kind {
	case "s3":
		objs := make([]s3Object, len(objects))
		for i, obj := range objects {
			objs[i] = s3Object{Bucket: obj.target, Object: obj.object}
		}
		payload = s3Preset{
			Buckets: targets,
			Objects: objs,
			ObjSize: sizeStr,
		}
	case "grpc":
		objs := make([]grpcObject, len(objects))
		for i, obj := range objects {
			objs[i] = grpcObject{Container: obj.target, Object: obj.object}
		}
		payload = grpcPreset{
			Containers: targets,
			Objects:    objs,
			ObjSize:    sizeStr,
		}
	default:
		return SaveResult{}, fmt.Errorf("unsupported preset kind %q", kind)
	}

	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return SaveResult{}, fmt.Errorf("marshal preset: %w", err)
	}
	data = append(data, '\n')

	if err := os.WriteFile(path, data, 0o644); err != nil {
		return SaveResult{}, fmt.Errorf("write preset file: %w", err)
	}

	return SaveResult{Targets: len(targets), Objects: len(objects)}, nil
}
