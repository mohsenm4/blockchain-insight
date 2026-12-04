package api

import (
	"context"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// Health is a liveness endpoint. It deliberately does not check dependencies:
// a temporary RPC or database outage should not cause an orchestrator restart loop.
func (s *Server) Health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// Ready checks the dependencies needed to serve normal requests. Redis is not
// required for readiness: when Redis is down, POST /send fails closed with 503,
// while reads and deposit watching can continue.
func (s *Server) Ready(c *gin.Context) {
	if s.client == nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "dependency": "rpc"})
		return
	}
	if _, err := s.client.GetLastBlockNumber(); err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "dependency": "rpc"})
		return
	}

	if pinger, ok := s.ledger.(interface{ Ping(context.Context) error }); ok {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()
		if err := pinger.Ping(ctx); err != nil {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "not_ready", "dependency": "database"})
			return
		}
	}

	c.JSON(http.StatusOK, gin.H{"status": "ready"})
}
