package native

import (
	"context"
	"crypto/ecdsa"
	"fmt"
	"sync"
	"time"

	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neofs-sdk-go/client"
	cid "github.com/nspcc-dev/neofs-sdk-go/container/id"
	neofsecdsa "github.com/nspcc-dev/neofs-sdk-go/crypto/ecdsa"
	"github.com/nspcc-dev/neofs-sdk-go/session/v2"
	"github.com/nspcc-dev/neofs-sdk-go/user"
	"github.com/nspcc-dev/neofs-sdk-go/version"
	"go.k6.io/k6/js/modules"
	"go.k6.io/k6/metrics"
)

// RootModule is the global module object type. It is instantiated once per test
// run and will be used to create k6/x/neofs/native module instances for each VU.
type RootModule struct {
	walletMu   sync.Mutex
	walletKeys map[walletCacheKey]string
}

// Native represents an instance of the module for every VU.
type Native struct {
	vu      modules.VU
	root    *RootModule
	metrics *metricSet
}

type metricSet struct {
	objPutTotal, objPutFails, objPutDuration             *metrics.Metric
	objGetTotal, objGetFails, objGetDuration, objGetTTFB *metrics.Metric
	objGetTTFBBody                                       *metrics.Metric
	objHeadTotal, objHeadFails, objHeadDuration          *metrics.Metric
	objListTotal, objListFails, objListDuration          *metrics.Metric
	objDeleteTotal, objDeleteFails, objDeleteDuration    *metrics.Metric
	cnrPutTotal, cnrPutFails, cnrPutDuration             *metrics.Metric
}

func newMetricSet(registry *metrics.Registry) *metricSet {
	return &metricSet{
		objPutTotal:       registry.MustNewMetric("neofs_obj_put_total", metrics.Counter),
		objPutFails:       registry.MustNewMetric("neofs_obj_put_fails", metrics.Counter),
		objPutDuration:    registry.MustNewMetric("neofs_obj_put_duration", metrics.Trend, metrics.Time),
		objGetTotal:       registry.MustNewMetric("neofs_obj_get_total", metrics.Counter),
		objGetFails:       registry.MustNewMetric("neofs_obj_get_fails", metrics.Counter),
		objGetDuration:    registry.MustNewMetric("neofs_obj_get_duration", metrics.Trend, metrics.Time),
		objGetTTFB:        registry.MustNewMetric("neofs_obj_get_ttfb", metrics.Trend, metrics.Time),
		objGetTTFBBody:    registry.MustNewMetric("neofs_obj_get_ttfb_body", metrics.Trend, metrics.Time),
		objHeadTotal:      registry.MustNewMetric("neofs_obj_head_total", metrics.Counter),
		objHeadFails:      registry.MustNewMetric("neofs_obj_head_fails", metrics.Counter),
		objHeadDuration:   registry.MustNewMetric("neofs_obj_head_duration", metrics.Trend, metrics.Time),
		objListTotal:      registry.MustNewMetric("neofs_obj_list_total", metrics.Counter),
		objListFails:      registry.MustNewMetric("neofs_obj_list_fails", metrics.Counter),
		objListDuration:   registry.MustNewMetric("neofs_obj_list_duration", metrics.Trend, metrics.Time),
		objDeleteTotal:    registry.MustNewMetric("neofs_obj_delete_total", metrics.Counter),
		objDeleteFails:    registry.MustNewMetric("neofs_obj_delete_fails", metrics.Counter),
		objDeleteDuration: registry.MustNewMetric("neofs_obj_delete_duration", metrics.Trend, metrics.Time),
		cnrPutTotal:       registry.MustNewMetric("neofs_cnr_put_total", metrics.Counter),
		cnrPutFails:       registry.MustNewMetric("neofs_cnr_put_fails", metrics.Counter),
		cnrPutDuration:    registry.MustNewMetric("neofs_cnr_put_duration", metrics.Trend, metrics.Time),
	}
}

// Ensure the interfaces are implemented correctly.
var (
	_ modules.Instance = &Native{}
	_ modules.Module   = &RootModule{}
)

func init() {
	modules.Register("k6/x/neofs/native", new(RootModule))
}

// NewModuleInstance implements the modules.Module interface and returns
// a new instance for each VU.
func (r *RootModule) NewModuleInstance(vu modules.VU) modules.Instance {
	return &Native{
		vu:      vu,
		root:    r,
		metrics: newMetricSet(vu.InitEnv().Registry),
	}
}

// Exports implements the modules.Instance interface and returns the exports
// of the JS module.
func (n *Native) Exports() modules.Exports {
	return modules.Exports{Default: n}
}

// defaultDialTimeout is what the SDK takes for a dial timeout of 0.
const defaultDialTimeout = 5 * time.Second

func (n *Native) Connect(endpoint, hexPrivateKey string, dialTimeout, streamTimeout int) (*Client, error) {
	var (
		cli *client.Client
		pk  *keys.PrivateKey
		err error
	)

	pk, err = keys.NewPrivateKey()
	if len(hexPrivateKey) != 0 {
		pk, err = keys.NewPrivateKeyFromHex(hexPrivateKey)
	}
	if err != nil {
		return nil, fmt.Errorf("invalid key: %w", err)
	}

	var (
		ctx     = n.vu.Context()
		prmInit client.PrmInit
		signer  = user.NewAutoIDSignerRFC6979(pk.PrivateKey)
	)

	connectTimeout := time.Duration(dialTimeout) * time.Second
	if connectTimeout <= 0 {
		connectTimeout = defaultDialTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()

	unaryTimeout := time.Duration(streamTimeout) * time.Second
	if streamTimeout > 0 {
		prmInit.SetStreamTimeout(unaryTimeout)
	}

	cli, err = client.New(prmInit)
	if err != nil {
		return nil, fmt.Errorf("client creation: %w", err)
	}

	err = cli.DialEndpoint(ctx, endpoint)
	if err != nil {
		return nil, fmt.Errorf("dial endpoint: %w", err)
	}

	endpointInfo, err := cli.EndpointInfo(ctx, client.PrmEndpointInfo{})
	if err != nil {
		return nil, fmt.Errorf("get endpoint info: %w", err)
	}

	_, epoch, err := parseNetworkInfo(ctx, cli)
	if err != nil {
		return nil, fmt.Errorf("get network info: %w", err)
	}

	var prmSessionCreate client.PrmSessionCreate
	prmSessionCreate.SetExp(epoch + sessionKeyLifetimeEpochs)
	sessionResp, err := cli.SessionCreate(ctx, signer, prmSessionCreate)
	if err != nil {
		return nil, fmt.Errorf("create session key: %w", err)
	}

	var key neofsecdsa.PublicKey
	err = key.Decode(sessionResp.PublicKey())
	if err != nil {
		return nil, fmt.Errorf("invalid public session key: %w", err)
	}

	tok, err := newSessionToken(signer, key, sessionTokenVersion(endpointInfo.LatestVersion()), time.Now())
	if err != nil {
		return nil, fmt.Errorf("session token: %w", err)
	}

	return &Client{
		vu:      n.vu,
		metrics: n.metrics,
		signer:  signer,
		owner:   signer.UserID(),
		tok:     tok,
		cli:     cli,

		unaryTimeout: unaryTimeout,
	}, nil
}

// sessionVerbs are the operations a [Client] does within its session, in the
// order a session context has to list them.
var sessionVerbs = []session.Verb{
	session.VerbObjectPut,
	session.VerbObjectGet,
	session.VerbObjectHead,
	session.VerbObjectDelete,
}

const (
	// sessionKeyLifetimeEpochs leaves headroom below the node's 720-epoch limit.
	sessionKeyLifetimeEpochs = 700
	// sessionLifetime is how long the session token is valid: longer than
	// any test runs.
	sessionLifetime = 10 * 365 * 24 * time.Hour
	// sessionClockSkew is how far the node's clock may be behind ours for
	// the token to be valid at once.
	sessionClockSkew = 30 * time.Second
)

// sessionTokenV1APIVersion is the first NeoFS API version that accepts V2
// session token version 1.
var sessionTokenV1APIVersion = version.New(2, 29)

func sessionTokenVersion(nodeAPI version.Version) uint32 {
	if nodeAPI.Compare(sessionTokenV1APIVersion) < 0 {
		return 0
	}
	return session.TokenCurrentVersion
}

// newSessionToken issues the one session token a [Client] sends with all its
// requests: it covers every operation of sessionVerbs in any container. Its
// subject is the session key the node created, which lets the node sign the
// objects the client puts.
//
// The token is the same for every request, so it is signed once here, not
// once per request, and a node, which remembers the tokens it has checked,
// verifies its signature once too.
func newSessionToken(signer user.Signer, sessionKey neofsecdsa.PublicKey, tokenVersion uint32, now time.Time) (session.Token, error) {
	var tok session.Token
	tok.SetVersion(tokenVersion)
	tok.SetIat(now.Add(-sessionClockSkew))
	tok.SetNbf(now.Add(-sessionClockSkew))
	tok.SetExp(now.Add(sessionLifetime))
	tok.SetFinal(true)

	if err := tok.AddSubject(session.NewTargetUser(user.NewFromECDSAPublicKey(ecdsa.PublicKey(sessionKey)))); err != nil {
		return tok, fmt.Errorf("add session key as subject: %w", err)
	}

	// The zero container ID is a wildcard: any container.
	anyContainer, err := session.NewContext(cid.ID{}, sessionVerbs)
	if err != nil {
		return tok, fmt.Errorf("create context: %w", err)
	}
	if err = tok.SetContexts([]session.Context{anyContainer}); err != nil {
		return tok, fmt.Errorf("set context: %w", err)
	}

	if err = tok.Sign(signer); err != nil {
		return tok, fmt.Errorf("sign: %w", err)
	}

	return tok, nil
}
