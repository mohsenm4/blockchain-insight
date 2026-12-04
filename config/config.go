package config

import (
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/spf13/viper"
)

const SepoliaChainID uint64 = 11155111

type Config struct {
	RPCURL          string `mapstructure:"rpc_url"`
	ArchiveRPCURL   string `mapstructure:"archive_rpc_url"`
	NetworkName     string `mapstructure:"network_name"`
	ExpectedChainID uint64 `mapstructure:"expected_chain_id"`
	TimeoutSec      int    `mapstructure:"timeout_sec"`
	TokenAddress    string `mapstructure:"token_address"`
	PrivateKey      string `mapstructure:"private_key"`
	DatabaseURL     string `mapstructure:"database_url"`
	RedisURL        string `mapstructure:"redis_url"`
	SendLimit       int64  `mapstructure:"send_limit"`
	Confirmations   uint64 `mapstructure:"confirmations"`
	Finality        uint64 `mapstructure:"finality"`
	Port            int    `mapstructure:"port"`
}

var ErrMissingRPCURL = errors.New("RPC_URL must be set (via app.env or environment)")
var ErrMissingPrivateKey = errors.New("PRIVATE_KEY must be set (via app.env or environment)")
var ErrMissingDatabaseURL = errors.New("DATABASE_URL must be set (via app.env or environment)")
var ErrMissingTokenAddress = errors.New("TOKEN_ADDRESS must be set to the Sepolia ERC20 contract address")
var ErrBadTimeout = errors.New("TIMEOUT_SEC must be more than 0")

// RPCTimeout is the longest one RPC call may take. A node that takes the
// request and never answers gives an error after it, instead of holding
// the caller forever.
func (c Config) RPCTimeout() time.Duration {
	return time.Duration(c.TimeoutSec) * time.Second
}

// ValidateChainID prevents a Sepolia-configured wallet from signing against
// an endpoint that belongs to another Ethereum network.
func (c Config) ValidateChainID(chainID *big.Int) error {
	if chainID == nil || !chainID.IsUint64() || chainID.Uint64() != c.ExpectedChainID {
		return fmt.Errorf("wrong Ethereum network: RPC chain ID is %v, expected %d (%s)", chainID, c.ExpectedChainID, c.NetworkName)
	}
	return nil
}

// LoadConfig reads app.env when present, then applies environment variables
// as overrides. Environment-only deployments (for example Kubernetes) are
// supported too, so the file is optional.
func LoadConfig(path string) (Config, error) {
	v := viper.New()
	v.SetConfigName("app")
	v.SetConfigType("env")
	v.AddConfigPath(path)
	v.AutomaticEnv()

	keys := []string{
		"rpc_url", "archive_rpc_url", "network_name", "expected_chain_id", "timeout_sec",
		"token_address", "private_key", "database_url", "redis_url", "send_limit",
		"confirmations", "finality", "port",
	}
	for _, key := range keys {
		envKey := strings.ToUpper(key)
		if err := v.BindEnv(key, envKey); err != nil {
			return Config{}, fmt.Errorf("bind %s: %w", envKey, err)
		}
	}

	v.SetDefault("network_name", "ethereum-sepolia")
	v.SetDefault("expected_chain_id", SepoliaChainID)
	v.SetDefault("timeout_sec", 10)
	v.SetDefault("confirmations", 12)
	v.SetDefault("finality", 64)
	v.SetDefault("redis_url", "")
	v.SetDefault("archive_rpc_url", "")
	v.SetDefault("send_limit", 5)
	v.SetDefault("port", 5050)

	configPath := filepath.Join(path, "app.env")
	if _, err := os.Stat(configPath); err == nil {
		if err := v.ReadInConfig(); err != nil {
			return Config{}, fmt.Errorf("read app.env: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Config{}, fmt.Errorf("stat app.env: %w", err)
	}

	var cfg Config
	if err := v.Unmarshal(&cfg); err != nil {
		return Config{}, fmt.Errorf("decode config: %w", err)
	}

	if cfg.RPCURL == "" {
		return Config{}, ErrMissingRPCURL
	}
	if err := validateRPCURL("RPC_URL", cfg.RPCURL); err != nil {
		return Config{}, err
	}
	if cfg.ArchiveRPCURL != "" {
		if err := validateRPCURL("ARCHIVE_RPC_URL", cfg.ArchiveRPCURL); err != nil {
			return Config{}, err
		}
	}
	if cfg.PrivateKey == "" {
		return Config{}, ErrMissingPrivateKey
	}
	if cfg.DatabaseURL == "" {
		return Config{}, ErrMissingDatabaseURL
	}
	if cfg.TokenAddress == "" {
		return Config{}, ErrMissingTokenAddress
	}
	if !common.IsHexAddress(cfg.TokenAddress) {
		return Config{}, fmt.Errorf("TOKEN_ADDRESS must be a valid 20-byte hex address")
	}
	if cfg.TimeoutSec <= 0 {
		return Config{}, ErrBadTimeout
	}
	if cfg.ExpectedChainID == 0 {
		return Config{}, fmt.Errorf("EXPECTED_CHAIN_ID must be more than 0")
	}
	if cfg.SendLimit <= 0 {
		return Config{}, fmt.Errorf("SEND_LIMIT must be more than 0")
	}
	if cfg.Confirmations == 0 {
		return Config{}, fmt.Errorf("CONFIRMATIONS must be more than 0")
	}
	if cfg.Finality < cfg.Confirmations {
		return Config{}, fmt.Errorf("FINALITY must be greater than or equal to CONFIRMATIONS")
	}
	if cfg.Port < 1 || cfg.Port > 65535 {
		return Config{}, fmt.Errorf("PORT must be between 1 and 65535 (got %d)", cfg.Port)
	}

	return cfg, nil
}

func validateRPCURL(name, raw string) error {
	u, err := url.ParseRequestURI(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("%s must be a valid HTTP(S) JSON-RPC URL", name)
	}
	return nil
}
