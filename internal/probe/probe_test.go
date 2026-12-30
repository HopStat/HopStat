package probe

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/HopStat/HopStat/internal/domain"
)

func stubLookup(t *testing.T, fn func(context.Context, string) ([]string, error)) {
	t.Helper()
	old := lookupAddr
	lookupAddr = fn
	t.Cleanup(func() { lookupAddr = old })
}

func TestPingArgs(t *testing.T) {
	if got := strings.Join(PingArgs(5, "192.0.2.1"), " "); got != "-c 5 -i 0.2 -W 2 192.0.2.1" {
		t.Fatalf("args = %q", got)
	}
}

func TestTracerouteNamesHopsInOrder(t *testing.T) {
	calls := make(chan string, 10)
	stubLookup(t, func(_ context.Context, ip string) ([]string, error) {
		calls <- ip
		switch ip {
		case "192.0.2.1":
			time.Sleep(20 * time.Millisecond) // answered last, printed first
			return []string{"r1.example.net.", "alias.example.net."}, nil
		case "2001:db8::1":
			return []string{"six.example.net."}, nil
		}
		return nil, errors.New("no such host")
	})
	var streamed []string
	ctx := domain.WithOnLine(context.Background(), func(line string) { streamed = append(streamed, line) })
	failure := errors.New("exit status 1")
	out, err := Traceroute(ctx, 7, "192.0.2.9", func(ctx context.Context, name string, args ...string) (string, error) {
		if got := name + " " + strings.Join(args, " "); got != "traceroute -n -m 7 -w 1 192.0.2.9" {
			t.Errorf("command = %q", got)
		}
		emit := domain.GetOnLine(ctx)
		emit("traceroute to 192.0.2.9 (192.0.2.9), 7 hops max, 60 byte packets")
		emit(" 1  192.0.2.1  0.5 ms  0.4 ms 192.0.2.2  0.6 ms !H")
		emit(" 2  * * *")
		emit(" 3  2001:db8::1  1.5 ms")
		emit(" 4  192.0.2.1  2.5 ms")
		return "ignored", failure
	})
	want := []string{
		"traceroute to 192.0.2.9 (192.0.2.9), 7 hops max, 60 byte packets",
		" 1  r1.example.net (192.0.2.1)  0.5 ms  0.4 ms 192.0.2.2 (192.0.2.2)  0.6 ms !H",
		" 2  * * *",
		" 3  six.example.net (2001:db8::1)  1.5 ms",
		" 4  r1.example.net (192.0.2.1)  2.5 ms",
	}
	if !reflect.DeepEqual(streamed, want) {
		t.Errorf("streamed:\n%s", strings.Join(streamed, "\n"))
	}
	if out != strings.Join(want, "\n")+"\n" {
		t.Errorf("output:\n%s", out)
	}
	if !errors.Is(err, failure) {
		t.Errorf("err = %v", err)
	}
	if len(calls) != 3 {
		t.Errorf("lookups = %d, want one per address", len(calls))
	}
}

// Broken reverse DNS on several hops costs one timeout, not one each, and a trace that was
// stopped still names the hops it found.
func TestTracerouteSlowNamesWaitTogether(t *testing.T) {
	stubLookup(t, func(ctx context.Context, _ string) ([]string, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	})
	ctx, cancel := context.WithCancel(context.Background())
	start := time.Now()
	out, _ := Traceroute(ctx, 30, "192.0.2.9", func(ctx context.Context, _ string, _ ...string) (string, error) {
		for _, ip := range []string{"192.0.2.1", "192.0.2.2", "192.0.2.3", "192.0.2.4"} {
			domain.GetOnLine(ctx)(" 1  " + ip + "  1 ms")
		}
		cancel()
		return "", nil
	})
	if took := time.Since(start); took < nameTimeout || took > 2*nameTimeout {
		t.Errorf("took %v", took)
	}
	if !strings.Contains(out, "192.0.2.4 (192.0.2.4)  1 ms") {
		t.Errorf("output:\n%s", out)
	}
}
