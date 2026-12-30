package standalone

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"sync"
	"time"

	"github.com/HopStat/HopStat/internal/circuitbreaker"
	"github.com/HopStat/HopStat/internal/config"
	"github.com/HopStat/HopStat/internal/domain"
	"github.com/HopStat/HopStat/internal/parser"
	"github.com/HopStat/HopStat/internal/probe"
	targetpkg "github.com/HopStat/HopStat/internal/target"
)

var commandContext = exec.CommandContext

func getOnLine(ctx context.Context) func(string) {
	return domain.GetOnLine(ctx)
}

type Driver struct {
	node           *domain.Node
	cfg            *config.Config
	parser         parser.OutputParser
	circuitBreaker *circuitbreaker.CircuitBreaker
}

func NewDriver(node *domain.Node, cfg *config.Config) (*Driver, error) {
	return &Driver{
		node:   node,
		cfg:    cfg,
		parser: parser.GetParser("generic"),
		// Every production call site builds a Driver per request (engine.go:148 and
		// :435, factory.go:17, agent_api.go:100/:140/:196, agent_stream.go:44/:96),
		// so this breaker is discarded before it can reach its threshold: the most
		// execs one Driver ever makes is BGPRoute's birdc-then-vtysh fallback, two.
		// The threshold of 5 is therefore currently unreachable.
		//
		// It is kept rather than removed because it is not dead code — Call runs on
		// every command — and it is the right place for "stop hammering a broken
		// node" if a Driver is ever cached per node. Lowering the threshold would be
		// actively harmful: at 2 a single unreachable host would open the circuit and
		// break the remaining commands of the same request. See
		// driver_circuit_test.go, which pins both halves.
		circuitBreaker: circuitbreaker.New(5, 30*time.Second),
	}, nil
}

// resolveTarget resolves a hostname to an IP in the node's address family. If target is
// already an IP, returns it unchanged.
func (d *Driver) resolveTarget(ctx context.Context, target string) (string, error) {
	return targetpkg.ResolveHostFor(ctx, target, d.node.AddressFamily)
}

func targetError(err error) error {
	if fe := targetpkg.FamilyError(err); fe != nil {
		return fe
	}
	if errors.Is(err, domain.ErrDNSNotFound) {
		return domain.ErrDNSNotFound
	}
	return domain.ErrInvalidTarget
}

func (d *Driver) Capabilities() []domain.CommandType {
	return d.node.EnabledCmds
}

func (d *Driver) TestConnection(ctx context.Context) error {
	return d.circuitBreaker.Call(func() error {
		return nil
	})
}

func (d *Driver) Ping(ctx context.Context, target string, count int) (*domain.PingResult, error) {
	if !d.node.CanExecute(domain.CmdPing) {
		return nil, domain.ErrCommandDisabled
	}
	resolved, err := d.resolveTarget(ctx, target)
	if err != nil {
		return nil, targetError(err)
	}

	out, err := d.execOrStream(ctx, "ping", probe.PingArgs(count, resolved)...)
	if err != nil {
		parsed, _ := d.parser.ParsePing(out)
		if parsed.PacketsSent == 0 {
			parsed.PacketsSent = count
		}
		if parsed.PacketsRecv == 0 && parsed.PacketLoss == 0 {
			parsed.PacketLoss = 100
		}
		return parsed, nil
	}
	return d.parser.ParsePing(out)
}

func (d *Driver) Traceroute(ctx context.Context, target string, maxHops int) (*domain.TracerouteResult, error) {
	if !d.node.CanExecute(domain.CmdTraceroute) {
		return nil, domain.ErrCommandDisabled
	}
	resolved, err := d.resolveTarget(ctx, target)
	if err != nil {
		return nil, targetError(err)
	}

	// An interrupted or failed traceroute still reports the hops it reached.
	out, _ := probe.Traceroute(ctx, maxHops, resolved, d.execOrStream)
	return d.parser.ParseTraceroute(out)
}

func (d *Driver) BGPRoute(ctx context.Context, prefix string) (*domain.BGPResult, error) {
	if !d.node.CanExecute(domain.CmdBGPRoute) {
		return nil, domain.ErrCommandDisabled
	}
	normalized, err := targetpkg.NormalizeBGPLookupFor(ctx, prefix, d.node.AddressFamily)
	if err != nil {
		return nil, targetError(err)
	}
	prefix = normalized
	ipv6 := strings.Contains(prefix, ":")

	bird := "birdc"
	if ipv6 {
		// BIRD 1.x serves IPv6 from a separate daemon.
		if _, err := exec.LookPath("birdc6"); err == nil {
			bird = "birdc6"
		}
	}
	if _, err := exec.LookPath(bird); err == nil {
		if out, err := d.execCmd(ctx, bird, "show", "route", "for", prefix, "all"); err == nil && out != "" {
			if result := parser.ParseBirdBGPOnly(out); len(result.Routes) > 0 {
				return result, nil
			}
		}
	}

	if _, err := exec.LookPath("vtysh"); err == nil {
		command := "show ip bgp " + prefix
		if ipv6 {
			command = "show bgp ipv6 unicast " + prefix
		}
		if out, err := d.execCmd(ctx, "vtysh", "-c", command); err == nil && out != "" {
			p := parser.GetParser("cisco")
			if result, _ := p.ParseBGPRoute(out); len(result.Routes) > 0 {
				return result, nil
			}
		}
	}

	return &domain.BGPResult{
		Raw: fmt.Sprintf("no BGP data for %s", prefix),
	}, nil
}

// execOrStream uses execCmdStream if an onLine callback is in the context, otherwise falls back to execCmd.
func (d *Driver) execOrStream(ctx context.Context, name string, args ...string) (string, error) {
	if onLine := getOnLine(ctx); onLine != nil {
		return d.execCmdStream(ctx, onLine, name, args...)
	}
	return d.execCmd(ctx, name, args...)
}

func (d *Driver) execCmd(ctx context.Context, name string, args ...string) (string, error) {
	var outBytes []byte
	err := d.circuitBreaker.Call(func() error {
		cmd := commandContext(ctx, name, args...)
		var err error
		outBytes, err = cmd.CombinedOutput()
		return err
	})
	return string(outBytes), err
}

func (d *Driver) execCmdStream(ctx context.Context, onLine func(string), name string, args ...string) (string, error) {
	var buf bytes.Buffer

	err := d.circuitBreaker.Call(func() error {
		cmd := commandContext(ctx, name, args...)
		stdout, err := cmd.StdoutPipe()
		if err != nil {
			return err
		}
		stderr, err := cmd.StderrPipe()
		if err != nil {
			stdout.Close()
			return err
		}
		defer stdout.Close()
		defer stderr.Close()

		if err := cmd.Start(); err != nil {
			return err
		}

		var mu sync.Mutex
		var wg sync.WaitGroup

		writeLine := func(line string) {
			mu.Lock()
			buf.WriteString(line)
			buf.WriteByte('\n')
			onLine(line)
			mu.Unlock()
		}

		wg.Add(2)
		go func() {
			defer wg.Done()
			scanner := bufio.NewScanner(stdout)
			for scanner.Scan() {
				writeLine(scanner.Text())
			}
		}()
		go func() {
			defer wg.Done()
			scanner := bufio.NewScanner(stderr)
			for scanner.Scan() {
				writeLine(scanner.Text())
			}
		}()

		wg.Wait()
		return cmd.Wait()
	})
	return buf.String(), err
}
