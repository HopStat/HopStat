package lgnode

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/HopStat/HopStat/internal/circuitbreaker"
	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
)

var (
	jsonMarshal    = json.Marshal
	newHTTPRequest = http.NewRequestWithContext
)

type Driver struct {
	node           *domain.Node
	cfg            *config.Config
	httpClient     *http.Client
	streamClient   *http.Client
	queryTimeout   time.Duration
	traceTimeout   time.Duration
	circuitBreaker *circuitbreaker.CircuitBreaker
}

const (
	defaultQueryTimeout = 30 * time.Second
	defaultTraceTimeout = 60 * time.Second
	// timeoutGrace covers the round trip on top of the query timeout.
	timeoutGrace = 5 * time.Second
)

func NewDriver(node *domain.Node, cfg *config.Config) (*Driver, error) {
	queryTimeout, traceTimeout := defaultQueryTimeout, defaultTraceTimeout
	if cfg != nil {
		if cfg.Query.DefaultTimeoutSec > 0 {
			queryTimeout = time.Duration(cfg.Query.DefaultTimeoutSec) * time.Second
		}
		if cfg.Query.TracerouteTimeoutSec > 0 {
			traceTimeout = time.Duration(cfg.Query.TracerouteTimeoutSec) * time.Second
		}
	}
	return &Driver{
		node:         node,
		cfg:          cfg,
		httpClient:   &http.Client{Timeout: 30 * time.Second, Transport: sharedAgentTransport},
		streamClient: &http.Client{Transport: sharedAgentTransport},
		queryTimeout: queryTimeout,
		traceTimeout: traceTimeout,
		// Every production call site builds a Driver per request
		// (factory.go:19, engine.go:148 and :435, agent_api.go:100/:140/:196,
		// agent_stream.go:44/:96), so this breaker is discarded before it can reach
		// its threshold, and the threshold of 5 is currently unreachable.
		//
		// It is kept rather than removed for the same reason as the standalone
		// driver: Call runs on every request, so this is unused configuration rather
		// than dead code, and it is the natural place for "stop hammering a broken
		// agent" if a Driver is ever cached per node.
		//
		// Unlike the standalone driver, nothing here turns an expected outcome into
		// a success: every path here reports transport failure as an error. So even
		// if a Driver were reused, this breaker would see only genuine agent
		// failures. See internal/driver/standalone/driver_circuit_test.go, which
		// measures and pins the standalone side of this.
		circuitBreaker: circuitbreaker.New(5, 30*time.Second),
	}, nil
}

func (d *Driver) Capabilities() []domain.CommandType {
	return d.node.EnabledCmds
}

func (d *Driver) TestConnection(ctx context.Context) error {
	return d.circuitBreaker.Call(func() error {
		req, err := newHTTPRequest(ctx, "GET", agentURL(d.node.AgentURL, "/agent/v1/health"), nil)
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", "Bearer "+d.node.AgentToken)
		resp, err := d.httpClient.Do(req)
		if err != nil {
			return err
		}
		defer closeAgentBody(resp.Body)
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("health check failed: %d", resp.StatusCode)
		}
		return nil
	})
}

func (d *Driver) Ping(ctx context.Context, target string, count int) (*domain.PingResult, error) {
	if !d.node.CanExecute(domain.CmdPing) {
		return nil, domain.ErrCommandDisabled
	}

	body := map[string]interface{}{
		"target": target,
		"count":  count,
	}

	if onLine := domain.GetOnLine(ctx); onLine != nil {
		var result domain.PingResult
		err := d.doAgentStreamRequest(ctx, "/agent/v1/ping/stream", body, onLine, &result)
		return &result, err
	}

	var result domain.PingResult
	err := d.doAgentRequest(ctx, "POST", "/agent/v1/ping", body, &result)
	return &result, err
}

func (d *Driver) Traceroute(ctx context.Context, target string, maxHops int) (*domain.TracerouteResult, error) {
	if !d.node.CanExecute(domain.CmdTraceroute) {
		return nil, domain.ErrCommandDisabled
	}

	body := map[string]interface{}{
		"target":   target,
		"max_hops": maxHops,
	}

	if onLine := domain.GetOnLine(ctx); onLine != nil {
		var result domain.TracerouteResult
		err := d.doAgentStreamRequest(ctx, "/agent/v1/traceroute/stream", body, onLine, &result)
		return &result, err
	}

	var result domain.TracerouteResult
	err := d.doAgentRequest(ctx, "POST", "/agent/v1/traceroute", body, &result)
	return &result, err
}

func (d *Driver) BGPRoute(ctx context.Context, prefix string) (*domain.BGPResult, error) {
	if !d.node.CanExecute(domain.CmdBGPRoute) {
		return nil, domain.ErrCommandDisabled
	}

	var result domain.BGPResult
	err := d.doAgentRequest(ctx, "POST", "/agent/v1/bgp/route", map[string]interface{}{
		"prefix": prefix,
	}, &result)
	return &result, err
}

// withQueryTimeout bounds a non-streaming query request. The engine carries the
// effective query timeout, which the admin panel may change, as the context deadline;
// without one the configured timeout applies.
func (d *Driver) withQueryTimeout(ctx context.Context, path string) (context.Context, context.CancelFunc) {
	if _, ok := ctx.Deadline(); ok {
		return ctx, func() {}
	}
	timeout := d.queryTimeout
	if strings.HasSuffix(path, "/traceroute") {
		timeout = d.traceTimeout
	}
	return context.WithTimeout(ctx, timeout+timeoutGrace)
}

func (d *Driver) doAgentRequest(ctx context.Context, method, path string, body interface{}, result interface{}) error {
	return d.circuitBreaker.Call(func() error {
		jsonBody, err := jsonMarshal(body)
		if err != nil {
			return err
		}

		ctx, cancel := d.withQueryTimeout(ctx, path)
		defer cancel()
		req, err := newHTTPRequest(ctx, method, agentURL(d.node.AgentURL, path), bytes.NewReader(jsonBody))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+d.node.AgentToken)

		// streamClient has no fixed timeout; the request context bounds this call.
		resp, err := d.streamClient.Do(req)
		if err != nil {
			return err
		}
		defer closeAgentBody(resp.Body)

		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("agent request failed: %d", resp.StatusCode)
		}

		return json.NewDecoder(resp.Body).Decode(result)
	})
}

func (d *Driver) doAgentStreamRequest(ctx context.Context, path string, body interface{}, onLine func(string), result interface{}) error {
	return d.circuitBreaker.Call(func() error {
		jsonBody, err := jsonMarshal(body)
		if err != nil {
			return err
		}

		req, err := newHTTPRequest(ctx, "POST", agentURL(d.node.AgentURL, path), bytes.NewReader(jsonBody))
		if err != nil {
			return err
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+d.node.AgentToken)
		req.Header.Set("Accept", "text/event-stream")

		resp, err := d.streamClient.Do(req)
		if err != nil {
			return err
		}
		defer closeAgentBody(resp.Body)

		if resp.StatusCode == http.StatusNotFound {
			return d.doAgentRequest(ctx, "POST", strings.TrimSuffix(path, "/stream"), body, result)
		}
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("agent stream request failed: %d", resp.StatusCode)
		}

		var streamErr error
		gotResult := false
		err = readSSE(resp.Body, func(event, data string) error {
			switch event {
			case "output", "":
				if event == "" && !strings.Contains(data, `"line"`) {
					return nil
				}
				line, err := parseOutputLine(data)
				if err != nil {
					return nil
				}
				if line != "" {
					onLine(line)
				}
			case "result":
				if err := json.Unmarshal([]byte(data), result); err != nil {
					return err
				}
				gotResult = true
			case "error":
				streamErr = parseStreamError(data)
			}
			return nil
		})
		if err != nil && err != io.EOF {
			return err
		}
		if streamErr != nil {
			return streamErr
		}
		if !gotResult {
			return fmt.Errorf("agent stream ended without result")
		}
		return nil
	})
}

func agentURL(base, path string) string {
	return strings.TrimRight(base, "/") + path
}

// closeAgentBody drains what is left of a response so the shared transport can reuse
// the connection.
func closeAgentBody(body io.ReadCloser) {
	_, _ = io.Copy(io.Discard, io.LimitReader(body, 64<<10))
	_ = body.Close()
}
