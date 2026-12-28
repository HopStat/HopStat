package agent

import (
	"context"
	"crypto/subtle"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/HopStat/HopStat/internal/config"
	"github.com/gin-gonic/gin"
)

type Agent struct {
	cfg    *config.Config
	router *gin.Engine
	server *http.Server
}

func New(cfg *config.Config) *Agent {
	gin.SetMode(gin.ReleaseMode)
	router := gin.New()
	router.Use(gin.Recovery())

	agent := &Agent{
		cfg:    cfg,
		router: router,
	}

	agent.setupRoutes()
	return agent
}

func (a *Agent) setupRoutes() {
	r := a.router

	r.Use(agentAuth(a.cfg.Agent.Token))

	v1 := r.Group("/agent/v1")
	{
		v1.POST("/ping", a.handlePing)
		v1.POST("/ping/stream", a.handlePingStream)
		v1.POST("/traceroute", a.handleTraceroute)
		v1.POST("/traceroute/stream", a.handleTracerouteStream)
		v1.POST("/bgp/route", a.handleBGPRoute)
		v1.GET("/capabilities", a.handleCapabilities)
		v1.GET("/health", a.handleHealth)
	}
}

// agentWriteTimeout outlasts the longest query timeout the server accepts (600s).
const agentWriteTimeout = 11 * time.Minute

func (a *Agent) Run(ctx context.Context) error {
	addr := net.JoinHostPort(a.cfg.Server.Host, strconv.Itoa(a.cfg.Agent.Port))
	a.server = &http.Server{
		Addr:              addr,
		Handler:           http.MaxBytesHandler(a.router, 1<<20), // 1 MiB max body
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      agentWriteTimeout,
		IdleTimeout:       120 * time.Second,
	}

	slog.Info("agent starting", "addr", addr)

	errCh := make(chan error, 1)
	go func() {
		errCh <- a.server.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		slog.Error("agent server error", "error", err)
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return a.server.Shutdown(shutdownCtx)
}

func agentAuth(token string) gin.HandlerFunc {
	want := []byte("Bearer " + token)
	return func(c *gin.Context) {
		auth := c.GetHeader("Authorization")
		if auth == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "missing authorization header"})
			return
		}

		if strings.TrimSpace(token) == "" || subtle.ConstantTimeCompare([]byte(auth), want) != 1 {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "invalid token"})
			return
		}

		c.Next()
	}
}

type pingRequest struct {
	Target string `json:"target" binding:"required"`
	Count  int    `json:"count"`
}

func bindPing(c *gin.Context) (pingRequest, bool) {
	var req pingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return req, false
	}
	if req.Count <= 0 {
		req.Count = 5
	}
	req.Count = min(req.Count, 50)
	return req, true
}

type tracerouteRequest struct {
	Target  string `json:"target" binding:"required"`
	MaxHops int    `json:"max_hops"`
}

func bindTraceroute(c *gin.Context) (tracerouteRequest, bool) {
	var req tracerouteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return req, false
	}
	if req.MaxHops <= 0 {
		req.MaxHops = 30
	}
	req.MaxHops = min(req.MaxHops, 64)
	return req, true
}

func (a *Agent) handlePing(c *gin.Context) {
	req, ok := bindPing(c)
	if !ok {
		return
	}

	result, err := runPing(c.Request.Context(), req.Target, req.Count)
	if err != nil {
		raw := ""
		if result != nil {
			raw = result.Raw
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "raw": raw, "packets_sent": req.Count})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *Agent) handleTraceroute(c *gin.Context) {
	req, ok := bindTraceroute(c)
	if !ok {
		return
	}

	result, err := runTraceroute(c.Request.Context(), req.Target, req.MaxHops)
	if err != nil {
		raw := ""
		if result != nil {
			raw = result.Raw
		}
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "raw": raw})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *Agent) handleBGPRoute(c *gin.Context) {
	var req struct {
		Prefix string `json:"prefix" binding:"required"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	if strings.Contains(req.Prefix, "/") {
		if _, _, err := net.ParseCIDR(req.Prefix); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid prefix"})
			return
		}
	} else {
		if net.ParseIP(req.Prefix) == nil {
			c.JSON(http.StatusBadRequest, gin.H{"error": "invalid IP address"})
			return
		}
	}

	result, err := runBGPRoute(c.Request.Context(), req.Prefix)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": err.Error(), "raw": ""})
		return
	}
	c.JSON(http.StatusOK, result)
}

func (a *Agent) handleCapabilities(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"commands": []string{"ping", "traceroute", "bgp_route"},
	})
}

func (a *Agent) handleHealth(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"status": "ok",
		"mode":   "agent",
	})
}
