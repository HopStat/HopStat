// Package probe holds what the server and the agent share about running ping and traceroute.
package probe

import (
	"context"
	"net"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/HopStat/HopStat/internal/domain"
)

// pingInterval is the shortest interval iputils allows an unprivileged user. At the default
// of one second a five-packet ping spends four seconds waiting to send.
const pingInterval = "0.2"

// nameTimeout bounds each reverse lookup. Lookups run side by side, so it is also about the
// most that names can add to a traceroute.
const nameTimeout = time.Second

// lookupAddr is the reverse DNS lookup; tests replace it.
var lookupAddr = net.DefaultResolver.LookupAddr

var tokenRe = regexp.MustCompile(`\S+`)

// PingArgs returns the ping arguments for count packets to an address.
func PingArgs(count int, addr string) []string {
	return []string{"-c", strconv.Itoa(count), "-i", pingInterval, "-W", "2", addr}
}

// Traceroute runs traceroute through run and returns its output with host names filled in.
//
// Left to itself traceroute looks up one name at a time and waits for each, so a single hop
// with broken reverse DNS stalls the whole trace for seconds. Here it prints addresses only,
// and the names are looked up side by side. Lines reach the caller's line callback in order
// and in traceroute's usual "host (address)" form.
func Traceroute(ctx context.Context, maxHops int, addr string, run func(ctx context.Context, name string, args ...string) (string, error)) (string, error) {
	n := newHopNamer(ctx)
	_, err := run(domain.WithOnLine(ctx, n.add), "traceroute", "-n", "-m", strconv.Itoa(maxHops), "-w", "1", addr)
	return n.finish(), err
}

type hopNamer struct {
	ctx    context.Context
	onLine func(string)
	queue  chan func() string
	done   chan struct{}
	out    strings.Builder

	mu    sync.Mutex
	names map[string]func() string
}

func newHopNamer(ctx context.Context) *hopNamer {
	n := &hopNamer{
		// Hops already found still get their names after the trace itself was stopped.
		ctx:    context.WithoutCancel(ctx),
		onLine: domain.GetOnLine(ctx),
		queue:  make(chan func() string, 256),
		done:   make(chan struct{}),
		names:  make(map[string]func() string),
	}
	go n.emit()
	return n
}

func (n *hopNamer) emit() {
	defer close(n.done)
	for render := range n.queue {
		line := render()
		n.out.WriteString(line)
		n.out.WriteByte('\n')
		if n.onLine != nil {
			n.onLine(line)
		}
	}
}

// add starts the lookups a line needs and queues it for output.
func (n *hopNamer) add(line string) {
	if strings.HasPrefix(line, "traceroute") {
		n.queue <- func() string { return line }
		return
	}
	for _, token := range tokenRe.FindAllString(line, -1) {
		if net.ParseIP(token) != nil {
			n.name(token)
		}
	}
	n.queue <- func() string {
		return tokenRe.ReplaceAllStringFunc(line, func(token string) string {
			if net.ParseIP(token) == nil {
				return token
			}
			return n.name(token)() + " (" + token + ")"
		})
	}
}

// name returns a function that waits for the host name of ip, looking it up once per trace.
// An address without a name stands for itself, as it does in traceroute's own output.
func (n *hopNamer) name(ip string) func() string {
	n.mu.Lock()
	defer n.mu.Unlock()
	if wait, ok := n.names[ip]; ok {
		return wait
	}
	found := make(chan struct{})
	name := ip
	go func() {
		defer close(found)
		ctx, cancel := context.WithTimeout(n.ctx, nameTimeout)
		defer cancel()
		if names, err := lookupAddr(ctx, ip); err == nil && len(names) > 0 {
			name = strings.TrimSuffix(names[0], ".")
		}
	}()
	wait := func() string {
		<-found
		return name
	}
	n.names[ip] = wait
	return wait
}

// finish waits for the queued lines and returns the whole output.
func (n *hopNamer) finish() string {
	close(n.queue)
	<-n.done
	return n.out.String()
}
