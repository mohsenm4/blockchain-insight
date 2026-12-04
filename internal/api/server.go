package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	_ "net/http/pprof" //nolint:gosec // G108: routed only when ENABLE_PPROF=true, see setupRouter
	"os"
	"time"

	"github.com/gin-contrib/gzip"
	"github.com/gin-gonic/gin"
	"github.com/mohsenm4/blockchain-insight/config"
	"github.com/mohsenm4/blockchain-insight/internal/enth"
	"github.com/mohsenm4/blockchain-insight/internal/sender"
	"github.com/patrickmn/go-cache"
	"golang.org/x/sync/singleflight"
)

type Server struct {
	client   EthClient
	config   config.Config
	router   *gin.Engine
	cach     *cache.Cache
	sfGroup  singleflight.Group
	ledger   Ledger
	sender   Sender
	limiter  RateLimiter // nil: /send is not rate limited
	closeRPC func()
}

const LastBlock = "last_block"

// NewServer verifies the configured RPC endpoint before starting the API.
// A mismatched chain ID is rejected so a Sepolia hot wallet cannot sign a
// transaction against an accidentally configured mainnet endpoint.
func NewServer(ctx context.Context, cfg config.Config, lg Ledger, limiter RateLimiter) (*Server, error) {
	eth, err := enth.Dial(ctx, cfg.RPCURL, cfg.RPCTimeout())
	if err != nil {
		return nil, fmt.Errorf("dial RPC: %w", err)
	}

	chainID, err := eth.ChainID(ctx)
	if err != nil {
		eth.Close()
		return nil, fmt.Errorf("read RPC chain ID: %w", err)
	}
	if err := cfg.ValidateChainID(chainID); err != nil {
		eth.Close()
		return nil, err
	}

	head, err := eth.BlockNumber(ctx)
	if err != nil {
		eth.Close()
		return nil, fmt.Errorf("read RPC block number: %w", err)
	}
	slog.Info("primary RPC connected", "network", cfg.NetworkName, "chain_id", chainID.String(), "head_block", head)

	client := &enth.Client{Eth: eth}
	snd, err := sender.NewERC20Sender(ctx, client.Eth, cfg.TokenAddress, cfg.PrivateKey)
	if err != nil {
		eth.Close()
		return nil, fmt.Errorf("initialize ERC20 sender: %w", err)
	}

	server := &Server{
		client:   client,
		config:   cfg,
		cach:     cache.New(cache.NoExpiration, 1*time.Hour),
		ledger:   lg,
		sender:   snd,
		limiter:  limiter,
		closeRPC: eth.Close,
	}
	server.setupRouter()
	return server, nil
}

// Close releases the primary RPC connection opened by NewServer.
func (s *Server) Close() {
	if s.closeRPC != nil {
		s.closeRPC()
	}
}

// setupRouter initializes the Gin router and sets up the routes and middleware.
func (s *Server) setupRouter() {
	router := gin.New()
	router.Use(SlogLogger(), gin.Recovery())
	router.Use(gzip.Gzip(gzip.BestSpeed))

	router.GET("/healthz", s.Health)
	router.GET("/readyz", s.Ready)
	router.GET("/balance/:address", s.GetAddressBalance)
	router.GET("/block/:id", s.GetBlockById)
	router.GET("/last/block", s.Cache(), s.GetLastBlock)
	router.POST("/watch", s.PostWatch)
	router.GET("/watch/:address/transfers", s.GetWatchTransfers)
	router.POST("/send", s.PostSend)
	router.GET("/tx/:hash", s.GetTx)

	// Swagger — mounted only when built with `-tags swagger`
	mountSwagger(router)

	if os.Getenv("ENABLE_PPROF") == "true" {
		router.GET("/debug/pprof/*any", gin.WrapH(http.DefaultServeMux))
	}

	s.router = router
}

// Start serves HTTP until ctx is cancelled, then shuts down gracefully.
func (s *Server) Start(ctx context.Context, addr string) error {
	srv := &http.Server{
		Addr:    addr,
		Handler: s.router,
		// A client that sends its headers slowly must not hold a
		// connection forever (Slowloris).
		ReadHeaderTimeout: 10 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		err := srv.ListenAndServe()
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
		// ctx is already cancelled. Shutdown needs its own deadline to let
		// in-flight requests finish.
		shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		return srv.Shutdown(shutdownCtx)
	}
}
