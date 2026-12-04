package main

import (
	"context"
	"fmt"
	"log"
	"math/big"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/ethereum/go-ethereum"
	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	"github.com/ethereum/go-ethereum/crypto"
	"github.com/mohsenm4/blockchain-insight/config"
	"github.com/mohsenm4/blockchain-insight/internal/contracts/erc20"
	"github.com/mohsenm4/blockchain-insight/internal/enth"
	"github.com/mohsenm4/blockchain-insight/internal/logging"
)

func main() {
	cfg, err := config.LoadConfig("../../")
	if err != nil {
		log.Fatalf("load config: %v", logging.SafeError(err))
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := enth.Dial(ctx, cfg.RPCURL, cfg.RPCTimeout())
	if err != nil {
		log.Fatalf("dial RPC: %v", logging.SafeError(err))
	}
	defer client.Close()

	chainID, err := client.ChainID(ctx)
	if err != nil {
		log.Fatalf("get chain ID: %v", logging.SafeError(err))
	}
	if err := cfg.ValidateChainID(chainID); err != nil {
		log.Fatalf("validate RPC network: %v", logging.SafeError(err))
	}

	prv := strings.TrimPrefix(cfg.PrivateKey, "0x")

	key, err := crypto.HexToECDSA(prv)
	if err != nil {
		log.Fatalf("parse private key: %v", logging.SafeError(err))
	}

	from := crypto.PubkeyToAddress(key.PublicKey)

	nonce, err := client.PendingNonceAt(ctx, from)
	if err != nil {
		log.Fatalf("get nonce: %v", logging.SafeError(err))
	}

	tip, err := client.SuggestGasTipCap(ctx)
	if err != nil {
		log.Fatalf("get gas tip cap: %v", logging.SafeError(err))
	}

	header, err := client.HeaderByNumber(ctx, nil)
	if err != nil {
		log.Fatalf("get latest block header: %v", logging.SafeError(err))
	}

	fee := new(big.Int).Mul(header.BaseFee, big.NewInt(2))
	feeCap := new(big.Int).Add(fee, tip)

	abi, err := erc20.ERC20MetaData.GetAbi()
	if err != nil {
		log.Fatal(logging.SafeError(err))
	}

	to := common.HexToAddress("0xb958BbF92100a04ab37CB00Ae1E6c1aA0f3B6CA9")
	amount := big.NewInt(1_000_000)

	data, err := abi.Pack("transfer", to, amount)
	if err != nil {
		log.Fatalf("pack data: %v", logging.SafeError(err))
	}

	token := common.HexToAddress(cfg.TokenAddress)
	gas, err := client.EstimateGas(ctx, ethereum.CallMsg{From: from, To: &token, Data: data})
	if err != nil {
		log.Fatalf("estimate gas: %v", logging.SafeError(err))
	}

	tx := types.NewTx(&types.DynamicFeeTx{
		ChainID:   chainID,
		Nonce:     nonce,
		GasTipCap: tip,
		GasFeeCap: feeCap,
		Gas:       gas,
		To:        &token,
		Value:     big.NewInt(0),
		Data:      data,
	})

	signedTx, err := types.SignTx(tx, types.NewLondonSigner(chainID), key)
	if err != nil {
		log.Fatalf("sign tx: %v", logging.SafeError(err))
	}

	err = client.SendTransaction(ctx, signedTx)
	if err != nil {
		log.Fatalf("send transaction: %v", logging.SafeError(err))
	}

	fmt.Println("signed tx hash:", signedTx.Hash().Hex())
	fmt.Println("estimated gas:", gas)
	fmt.Printf("signed tx: %x\n", signedTx.Hash())
	fmt.Println("address  :", from.Hex())
	fmt.Println("chain ID :", chainID)
	fmt.Println("nonce    :", nonce)
	fmt.Println("tip cap  :", tip)
	fmt.Println("block    :", header.Number)
	fmt.Println("fee cap  :", feeCap)
	fmt.Printf("data: %x\n", data)

}
