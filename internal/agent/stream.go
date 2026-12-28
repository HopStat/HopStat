package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/HopStat/HopStat/internal/domain"
	"github.com/gin-gonic/gin"
)

// The stream endpoints speak the same SSE protocol as the server-mounted agent API.

func writeSSE(c *gin.Context, event string, payload interface{}) {
	data, _ := json.Marshal(payload)
	fmt.Fprintf(c.Writer, "event: %s\ndata: %s\n\n", event, data)
	c.Writer.Flush()
}

func startSSE(c *gin.Context) context.Context {
	c.Header("Content-Type", "text/event-stream")
	c.Header("Cache-Control", "no-cache")
	c.Header("Connection", "keep-alive")
	c.Header("X-Accel-Buffering", "no")
	return domain.WithOnLine(c.Request.Context(), func(line string) {
		writeSSE(c, "output", gin.H{"line": line})
	})
}

func (a *Agent) handlePingStream(c *gin.Context) {
	req, ok := bindPing(c)
	if !ok {
		return
	}
	result, err := runPing(startSSE(c), req.Target, req.Count)
	if err != nil {
		writeSSE(c, "error", gin.H{"error": err.Error()})
		return
	}
	writeSSE(c, "result", result)
}

func (a *Agent) handleTracerouteStream(c *gin.Context) {
	req, ok := bindTraceroute(c)
	if !ok {
		return
	}
	result, err := runTraceroute(startSSE(c), req.Target, req.MaxHops)
	if err != nil {
		writeSSE(c, "error", gin.H{"error": err.Error()})
		return
	}
	writeSSE(c, "result", result)
}
