package native

import (
	"encoding/hex"
	"errors"
	"fmt"
	"os"

	"github.com/nspcc-dev/neo-go/pkg/wallet"
	"go.yaml.in/yaml/v3"
)

type walletCacheKey struct {
	walletPath string
	configPath string
	password   string
	address    string
}

type cliWalletConfig struct {
	Password string `yaml:"password"`
	Address  string `yaml:"address"`
}

// LoadWalletKey decrypts an account from a NEP-6 wallet file and returns its hex-encoded private key.
// Optional params keys are "config" (neofs-cli YAML path), "password", and "address".
func (n *Native) LoadWalletKey(walletPath string, params map[string]string) (string, error) {
	if walletPath == "" {
		return "", errors.New("wallet path is empty")
	}

	cacheKey := walletCacheKey{
		walletPath: walletPath,
		configPath: params["config"],
		password:   params["password"],
		address:    params["address"],
	}

	n.root.walletMu.Lock()
	defer n.root.walletMu.Unlock()

	if cached, ok := n.root.walletKeys[cacheKey]; ok {
		return cached, nil
	}

	hexKey, err := loadWalletKeyUncached(walletPath, cacheKey.configPath, cacheKey.password, cacheKey.address)
	if err != nil {
		return "", err
	}

	if n.root.walletKeys == nil {
		n.root.walletKeys = make(map[walletCacheKey]string)
	}
	n.root.walletKeys[cacheKey] = hexKey
	return hexKey, nil
}

func loadWalletKeyUncached(walletPath, configPath, password, address string) (string, error) {
	if configPath != "" {
		cfg, err := loadCLIWalletConfig(configPath)
		if err != nil {
			return "", err
		}
		if password == "" {
			password = cfg.Password
		}
		if address == "" {
			address = cfg.Address
		}
	}

	w, err := wallet.NewWalletFromFile(walletPath)
	if err != nil {
		return "", fmt.Errorf("read wallet %s: %w", walletPath, err)
	}
	defer w.Close()

	acc, err := selectWalletAccount(w, address, walletPath)
	if err != nil {
		return "", err
	}

	if err := acc.Decrypt(password, w.Scrypt); err != nil {
		return "", fmt.Errorf("decrypt account %s: %w", acc.Address, err)
	}

	pk := acc.PrivateKey()
	if pk == nil {
		return "", fmt.Errorf("account %s has no private key", acc.Address)
	}

	return hex.EncodeToString(pk.Bytes()), nil
}

func loadCLIWalletConfig(path string) (cliWalletConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return cliWalletConfig{}, fmt.Errorf("read wallet config %s: %w", path, err)
	}

	var cfg cliWalletConfig
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		return cliWalletConfig{}, fmt.Errorf("parse wallet config %s: %w", path, err)
	}

	return cfg, nil
}

func selectWalletAccount(w *wallet.Wallet, address, walletPath string) (*wallet.Account, error) {
	if len(w.Accounts) == 0 {
		return nil, fmt.Errorf("wallet %s has no accounts", walletPath)
	}

	if address != "" {
		for _, acc := range w.Accounts {
			if acc.Address == address {
				return acc, nil
			}
		}
		return nil, fmt.Errorf("account %s not found in wallet %s", address, walletPath)
	}

	for _, acc := range w.Accounts {
		if acc.Default {
			return acc, nil
		}
	}

	return w.Accounts[0], nil
}
