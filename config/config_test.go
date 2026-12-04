package config

import (
	"math/big"
	"os"
	"path/filepath"
	"testing"
)

const testTokenAddress = "0x1c7D4B196Cb0C7B01d743Fbc6116a902379C7238"

func setRequiredEnv(t *testing.T) {
	t.Helper()
	t.Setenv("RPC_URL", "https://sepolia.example.invalid/v3/test")
	t.Setenv("PRIVATE_KEY", "0123456789abcdef")
	t.Setenv("DATABASE_URL", "postgres://user:pass@localhost:5432/ledger?sslmode=disable")
	t.Setenv("TOKEN_ADDRESS", testTokenAddress)
}

func TestLoadConfigFromEnvironmentWithoutAppEnv(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("PORT", "5051")
	t.Setenv("EXPECTED_CHAIN_ID", "11155111")

	cfg, err := LoadConfig(t.TempDir())
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.RPCURL != "https://sepolia.example.invalid/v3/test" {
		t.Fatalf("RPCURL = %q", cfg.RPCURL)
	}
	if cfg.ExpectedChainID != SepoliaChainID {
		t.Fatalf("ExpectedChainID = %d, want %d", cfg.ExpectedChainID, SepoliaChainID)
	}
	if cfg.Port != 5051 {
		t.Fatalf("Port = %d, want 5051", cfg.Port)
	}
	if cfg.NetworkName != "ethereum-sepolia" {
		t.Fatalf("NetworkName = %q", cfg.NetworkName)
	}
}

func TestEnvironmentOverridesAppEnv(t *testing.T) {
	setRequiredEnv(t)
	dir := t.TempDir()
	contents := "RPC_URL=https://file.example.invalid/rpc\nPRIVATE_KEY=file-key\nDATABASE_URL=postgres://file\nTOKEN_ADDRESS=" + testTokenAddress + "\nPORT=5000\n"
	if err := os.WriteFile(filepath.Join(dir, "app.env"), []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RPC_URL", "https://env.example.invalid/rpc")
	t.Setenv("PORT", "5052")

	cfg, err := LoadConfig(dir)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.RPCURL != "https://env.example.invalid/rpc" {
		t.Fatalf("RPCURL = %q, want environment override", cfg.RPCURL)
	}
	if cfg.Port != 5052 {
		t.Fatalf("Port = %d, want 5052", cfg.Port)
	}
}

func TestLoadConfigRejectsInvalidRPCURL(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("RPC_URL", "ftp://google.com")
	if _, err := LoadConfig(t.TempDir()); err == nil {
		t.Fatal("LoadConfig accepted an invalid RPC URL scheme; want validation error")
	}
}

func TestLoadConfigRejectsInvalidTokenAddress(t *testing.T) {
	setRequiredEnv(t)
	t.Setenv("TOKEN_ADDRESS", "not-an-address")
	if _, err := LoadConfig(t.TempDir()); err == nil {
		t.Fatal("LoadConfig accepted invalid TOKEN_ADDRESS")
	}
}

func TestValidateChainID(t *testing.T) {
	cfg := Config{ExpectedChainID: SepoliaChainID, NetworkName: "ethereum-sepolia"}
	if err := cfg.ValidateChainID(new(big.Int).SetUint64(SepoliaChainID)); err != nil {
		t.Fatalf("ValidateChainID(Sepolia): %v", err)
	}
	if err := cfg.ValidateChainID(big.NewInt(1)); err == nil {
		t.Fatal("ValidateChainID accepted Ethereum mainnet for a Sepolia config")
	}
	if err := cfg.ValidateChainID(nil); err == nil {
		t.Fatal("ValidateChainID accepted a nil chain ID")
	}
}
