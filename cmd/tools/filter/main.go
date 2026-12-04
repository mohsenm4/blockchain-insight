package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ethereum/go-ethereum/common"
	"github.com/mohsenm4/blockchain-insight/config"
	"github.com/mohsenm4/blockchain-insight/internal/contracts/erc20"
	"github.com/mohsenm4/blockchain-insight/internal/enth"
	"github.com/mohsenm4/blockchain-insight/internal/logging"
	"github.com/mohsenm4/blockchain-insight/internal/watch"
)

func main() {

	cfg, err := config.LoadConfig("../../")
	if err != nil {
		log.Fatal(logging.SafeError(err))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	client, err := enth.Dial(ctx, cfg.RPCURL, cfg.RPCTimeout())
	if err != nil {
		log.Fatal(logging.SafeError(err))
	}
	defer client.Close()

	chainID, err := client.ChainID(ctx)
	if err != nil {
		log.Fatal(logging.SafeError(err))
	}
	if err := cfg.ValidateChainID(chainID); err != nil {
		log.Fatal(logging.SafeError(err))
	}

	token, err := erc20.NewERC20(common.HexToAddress(cfg.TokenAddress), client)
	if err != nil {
		log.Fatal(logging.SafeError(err))
	}

	src := watch.NewERC20Source(client, token)
	head, err := src.BlockNumber(ctx)
	if err != nil {
		log.Fatal(logging.SafeError(err))
	}

	printBatch := func(ctx context.Context, b watch.Batch) error {
		for _, tr := range b.Transfers {
			fmt.Printf("block=%d idx=%d %s -> %s value=%s tx=%s\n",
				tr.Block, tr.Index, tr.From.Hex(), tr.To.Hex(), tr.Value, tr.Tx.Hex())
		}
		return nil
	}

	if err := watch.Run(ctx, src, head, 10*time.Second, printBatch); err != nil {
		log.Println("watcher stopped:", logging.SafeError(err))
	}
}
