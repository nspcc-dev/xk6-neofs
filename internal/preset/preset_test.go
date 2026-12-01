package preset

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"go.k6.io/k6/js/modulestest"
)

func newTestInstance(ctx context.Context, root *RootModule) *Preset {
	vu := &modulestest.VU{CtxField: ctx}
	return root.NewModuleInstance(vu).(*Preset)
}

func TestTargetsSynchronization(t *testing.T) {
	root := new(RootModule)
	setupInst := newTestInstance(context.Background(), root)

	const totalCreators = 4
	require.NoError(t, setupInst.InitTargets(totalCreators))

	waiterStarted := make(chan struct{})
	waiterDone := make(chan error, 2)
	for range 2 {
		inst := newTestInstance(context.Background(), root)
		go func() {
			waiterStarted <- struct{}{}
			waiterDone <- inst.WaitTargets()
		}()
	}
	for range 2 {
		<-waiterStarted
	}

	// Simulate 3 successful target creations and 1 failed creation.
	var wg sync.WaitGroup
	for i := range totalCreators {
		inst := newTestInstance(context.Background(), root)
		wg.Go(func() {
			if i < totalCreators-1 {
				inst.AddTarget(fmt.Sprintf("target-%d", i))
			}
			inst.TargetDone()
		})
	}
	wg.Wait()

	for range 2 {
		select {
		case err := <-waiterDone:
			require.NoError(t, err)
		case <-time.After(5 * time.Second):
			t.Fatal("WaitTargets did not unblock after all creators finished")
		}
	}

	targets := setupInst.Targets()
	require.ElementsMatch(t, []string{"target-0", "target-1", "target-2"}, targets)

	// Mutating the returned snapshot must not affect shared state.
	targets[0] = "mutated"
	require.NotContains(t, setupInst.Targets(), "mutated")
}

func TestWaitTargetsContextCancel(t *testing.T) {
	root := new(RootModule)
	ctx, cancel := context.WithCancel(context.Background())
	inst := newTestInstance(ctx, root)

	require.NoError(t, inst.InitTargets(1))

	errCh := make(chan error, 1)
	go func() {
		errCh <- inst.WaitTargets()
	}()

	cancel()

	select {
	case err := <-errCh:
		require.ErrorIs(t, err, context.Canceled)
	case <-time.After(5 * time.Second):
		t.Fatal("WaitTargets did not return on context cancellation")
	}
}

func TestInitTargetsEdgeCasesAndSetTargets(t *testing.T) {
	root := new(RootModule)
	inst := newTestInstance(context.Background(), root)

	require.Error(t, inst.InitTargets(-1))

	require.NoError(t, inst.InitTargets(0))
	require.NoError(t, inst.WaitTargets())
	require.Empty(t, inst.Targets())
	require.NotNil(t, inst.Targets())

	input := []string{"b1", "b2"}
	inst.SetTargets(input)
	input[0] = "changed"
	require.NoError(t, inst.WaitTargets())
	require.Equal(t, []string{"b1", "b2"}, inst.Targets())
}

func TestSaveS3AndGRPC(t *testing.T) {
	t.Run("s3 with objects", func(t *testing.T) {
		root := new(RootModule)
		inst := newTestInstance(context.Background(), root)
		inst.SetTargets([]string{"bucket-a", "bucket-b"})

		var wg sync.WaitGroup
		for i := range 4 {
			vuInst := newTestInstance(context.Background(), root)
			wg.Go(func() {
				bucket := "bucket-a"
				if i%2 == 1 {
					bucket = "bucket-b"
				}
				vuInst.AddObject(bucket, fmt.Sprintf("obj-%d", i))
			})
		}
		wg.Wait()

		outPath := filepath.Join(t.TempDir(), "s3.json")
		res, err := inst.Save(outPath, "s3", 1024)
		require.NoError(t, err)
		require.Equal(t, SaveResult{Targets: 2, Objects: 4}, res)

		raw, err := os.ReadFile(outPath)
		require.NoError(t, err)

		var got struct {
			Buckets []string `json:"buckets"`
			Objects []struct {
				Bucket string `json:"bucket"`
				Object string `json:"object"`
			} `json:"objects"`
			ObjSize string `json:"obj_size"`
		}
		require.NoError(t, json.Unmarshal(raw, &got))
		require.Equal(t, []string{"bucket-a", "bucket-b"}, got.Buckets)
		require.Equal(t, "1024 Kb", got.ObjSize)
		require.Len(t, got.Objects, 4)
		for _, obj := range got.Objects {
			require.Contains(t, []string{"bucket-a", "bucket-b"}, obj.Bucket)
			require.NotEmpty(t, obj.Object)
		}
	})

	t.Run("grpc with zero objects", func(t *testing.T) {
		root := new(RootModule)
		inst := newTestInstance(context.Background(), root)
		inst.SetTargets([]string{"cid-1"})

		outPath := filepath.Join(t.TempDir(), "grpc.json")
		res, err := inst.Save(outPath, "grpc", 0)
		require.NoError(t, err)
		require.Equal(t, SaveResult{Targets: 1, Objects: 0}, res)

		raw, err := os.ReadFile(outPath)
		require.NoError(t, err)
		require.JSONEq(t, `{
  "containers": ["cid-1"],
  "objects": [],
  "obj_size": "0 Kb"
}`, string(raw))
	})

	t.Run("grpc with objects", func(t *testing.T) {
		root := new(RootModule)
		inst := newTestInstance(context.Background(), root)
		inst.SetTargets([]string{"cid-1"})
		inst.AddObject("cid-1", "oid-1")

		outPath := filepath.Join(t.TempDir(), "grpc.json")
		res, err := inst.Save(outPath, "grpc", 64)
		require.NoError(t, err)
		require.Equal(t, SaveResult{Targets: 1, Objects: 1}, res)

		raw, err := os.ReadFile(outPath)
		require.NoError(t, err)
		require.JSONEq(t, `{
  "containers": ["cid-1"],
  "objects": [{"container": "cid-1", "object": "oid-1"}],
  "obj_size": "64 Kb"
}`, string(raw))
	})

	t.Run("validation errors", func(t *testing.T) {
		root := new(RootModule)
		inst := newTestInstance(context.Background(), root)
		dir := t.TempDir()

		_, err := inst.Save("", "s3", 1)
		require.Error(t, err)

		_, err = inst.Save(filepath.Join(dir, "out.json"), "s3", -1)
		require.Error(t, err)

		_, err = inst.Save(filepath.Join(dir, "out.json"), "http", 1)
		require.Error(t, err)

		_, err = inst.Save(filepath.Join(dir, "missing", "out.json"), "s3", 1)
		require.Error(t, err)
	})
}

func TestLoadTargets(t *testing.T) {
	root := new(RootModule)
	inst := newTestInstance(context.Background(), root)
	dir := t.TempDir()

	t.Run("s3 roundtrip", func(t *testing.T) {
		inst.SetTargets([]string{"b1", "b2"})
		path := filepath.Join(dir, "s3.json")
		_, err := inst.Save(path, "s3", 4)
		require.NoError(t, err)

		got, err := inst.LoadTargets(path, "s3")
		require.NoError(t, err)
		require.Equal(t, []string{"b1", "b2"}, got)
	})

	t.Run("grpc roundtrip", func(t *testing.T) {
		inst.SetTargets([]string{"c1"})
		path := filepath.Join(dir, "grpc.json")
		_, err := inst.Save(path, "grpc", 8)
		require.NoError(t, err)

		got, err := inst.LoadTargets(path, "grpc")
		require.NoError(t, err)
		require.Equal(t, []string{"c1"}, got)
	})

	t.Run("errors", func(t *testing.T) {
		_, err := inst.LoadTargets("", "s3")
		require.Error(t, err)

		_, err = inst.LoadTargets(filepath.Join(dir, "missing.json"), "s3")
		require.Error(t, err)

		badJSON := filepath.Join(dir, "bad.json")
		require.NoError(t, os.WriteFile(badJSON, []byte("{"), 0o600))
		_, err = inst.LoadTargets(badJSON, "s3")
		require.Error(t, err)

		wrongSchema := filepath.Join(dir, "wrong.json")
		require.NoError(t, os.WriteFile(wrongSchema, []byte(`{"containers":["c1"]}`), 0o600))
		_, err = inst.LoadTargets(wrongSchema, "s3")
		require.ErrorContains(t, err, "buckets")

		_, err = inst.LoadTargets(wrongSchema, "http")
		require.Error(t, err)
	})
}
