package native

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/nspcc-dev/neo-go/pkg/crypto/keys"
	"github.com/nspcc-dev/neo-go/pkg/wallet"
	"github.com/stretchr/testify/require"
	"go.k6.io/k6/js/modulestest"
)

type testAccount struct {
	address  string
	hexKey   string
	password string
	isDef    bool
}

func writeTestWallet(t *testing.T, accounts []testAccount) (string, []testAccount) {
	t.Helper()

	scryptParams := keys.ScryptParams{N: 2, R: 1, P: 1}
	w := wallet.NewInMemoryWallet()
	w.Scrypt = scryptParams

	out := make([]testAccount, len(accounts))
	for i, spec := range accounts {
		acc, err := wallet.NewAccount()
		require.NoError(t, err)

		hexKey := hex.EncodeToString(acc.PrivateKey().Bytes())
		acc.Default = spec.isDef
		require.NoError(t, acc.Encrypt(spec.password, scryptParams))
		w.AddAccount(acc)

		out[i] = testAccount{
			address:  acc.Address,
			hexKey:   hexKey,
			password: spec.password,
			isDef:    spec.isDef,
		}
	}

	raw, err := w.JSON()
	require.NoError(t, err)

	path := filepath.Join(t.TempDir(), "wallet.json")
	require.NoError(t, os.WriteFile(path, raw, 0o600))
	return path, out
}

func newTestNative(t *testing.T, root *RootModule) *Native {
	t.Helper()
	rt := modulestest.NewRuntime(t)
	return root.NewModuleInstance(rt.VU).(*Native)
}

func TestLoadWalletKey(t *testing.T) {
	t.Run("password param selects default account", func(t *testing.T) {
		walletPath, accs := writeTestWallet(t, []testAccount{
			{password: "p1", isDef: false},
			{password: "p2", isDef: true},
		})

		n := newTestNative(t, new(RootModule))
		got, err := n.LoadWalletKey(walletPath, map[string]string{"password": "p2"})
		require.NoError(t, err)
		require.Equal(t, accs[1].hexKey, got)

		pk, err := keys.NewPrivateKeyFromHex(got)
		require.NoError(t, err)
		require.Equal(t, accs[1].address, pk.Address())
	})

	t.Run("falls back to first account when no default is marked", func(t *testing.T) {
		walletPath, accs := writeTestWallet(t, []testAccount{
			{password: "", isDef: false},
			{password: "other", isDef: false},
		})

		n := newTestNative(t, new(RootModule))
		got, err := n.LoadWalletKey(walletPath, nil)
		require.NoError(t, err)
		require.Equal(t, accs[0].hexKey, got)
	})

	t.Run("loads password and address from YAML config", func(t *testing.T) {
		walletPath, accs := writeTestWallet(t, []testAccount{
			{password: "p1", isDef: true},
			{password: "secret", isDef: false},
		})

		cfgPath := filepath.Join(t.TempDir(), "config.yml")
		cfgYAML := fmt.Sprintf("password: secret\naddress: %s\n", accs[1].address)
		require.NoError(t, os.WriteFile(cfgPath, []byte(cfgYAML), 0o600))

		n := newTestNative(t, new(RootModule))
		got, err := n.LoadWalletKey(walletPath, map[string]string{"config": cfgPath})
		require.NoError(t, err)
		require.Equal(t, accs[1].hexKey, got)
	})

	t.Run("explicit params override YAML config", func(t *testing.T) {
		walletPath, accs := writeTestWallet(t, []testAccount{
			{password: "first-pass", isDef: false},
			{password: "second-pass", isDef: false},
		})

		cfgPath := filepath.Join(t.TempDir(), "config.yml")
		cfgYAML := fmt.Sprintf("password: first-pass\naddress: %s\n", accs[0].address)
		require.NoError(t, os.WriteFile(cfgPath, []byte(cfgYAML), 0o600))

		n := newTestNative(t, new(RootModule))
		got, err := n.LoadWalletKey(walletPath, map[string]string{
			"config":   cfgPath,
			"password": "second-pass",
			"address":  accs[1].address,
		})
		require.NoError(t, err)
		require.Equal(t, accs[1].hexKey, got)
	})

	t.Run("caches decrypted key on RootModule across VUs", func(t *testing.T) {
		walletPath, accs := writeTestWallet(t, []testAccount{
			{password: "cached-pass", isDef: true},
		})

		root := new(RootModule)
		vu1 := newTestNative(t, root)
		vu2 := newTestNative(t, root)

		first, err := vu1.LoadWalletKey(walletPath, map[string]string{"password": "cached-pass"})
		require.NoError(t, err)
		require.Equal(t, accs[0].hexKey, first)

		// Remove the file so a cache miss would fail.
		require.NoError(t, os.Remove(walletPath))

		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				got, callErr := vu2.LoadWalletKey(walletPath, map[string]string{"password": "cached-pass"})
				require.NoError(t, callErr)
				require.Equal(t, accs[0].hexKey, got)
			})
		}
		wg.Wait()
	})

	t.Run("error cases", func(t *testing.T) {
		walletPath, _ := writeTestWallet(t, []testAccount{
			{password: "right", isDef: true},
		})
		emptyWalletPath, _ := writeTestWallet(t, nil)

		dir := t.TempDir()
		badYAML := filepath.Join(dir, "bad.yml")
		require.NoError(t, os.WriteFile(badYAML, []byte(":\tnot: [yaml"), 0o600))

		n := newTestNative(t, new(RootModule))

		_, err := n.LoadWalletKey("", nil)
		require.Error(t, err)

		_, err = n.LoadWalletKey(filepath.Join(dir, "missing.json"), nil)
		require.Error(t, err)

		_, err = n.LoadWalletKey(emptyWalletPath, nil)
		require.Error(t, err)

		_, err = n.LoadWalletKey(walletPath, map[string]string{"password": "wrong"})
		require.Error(t, err)

		_, err = n.LoadWalletKey(walletPath, map[string]string{
			"password": "right",
			"address":  "NonExistentAddress",
		})
		require.Error(t, err)

		_, err = n.LoadWalletKey(walletPath, map[string]string{"config": filepath.Join(dir, "missing.yml")})
		require.Error(t, err)

		_, err = n.LoadWalletKey(walletPath, map[string]string{"config": badYAML})
		require.Error(t, err)
	})
}
