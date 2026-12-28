package hoststats

import (
	"errors"
	"strings"
	"testing"
	"testing/iotest"
)

func TestParseCPUSample(t *testing.T) {
	// user nice system idle iowait irq softirq steal guest guest_nice
	got, err := parseCPUSample(strings.NewReader("cpu  100 10 20 300 40 1 2 3 50 5\ncpu0 1 2 3 4\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := cpuSample{idle: 340, total: 476}
	if got != want {
		t.Fatalf("parseCPUSample = %+v, want %+v", got, want)
	}

	got, err = parseCPUSample(strings.NewReader("cpu 1 2 3 4\n"))
	if err != nil || got != (cpuSample{idle: 4, total: 10}) {
		t.Fatalf("legacy line = %+v, %v", got, err)
	}
}

func TestParseCPUSampleErrors(t *testing.T) {
	for _, in := range []string{"", "notcpu 1 2 3 4\n", "cpu 1 2 3\n", "cpu a b c d\n"} {
		if _, err := parseCPUSample(strings.NewReader(in)); err == nil {
			t.Errorf("parseCPUSample(%q): expected error", in)
		}
	}
	boom := errors.New("boom")
	if _, err := parseCPUSample(iotest.ErrReader(boom)); !errors.Is(err, boom) {
		t.Fatalf("read error = %v", err)
	}
}

func TestCPUBusyPercent(t *testing.T) {
	cases := []struct {
		first, second cpuSample
		want          float64
	}{
		{cpuSample{idle: 100, total: 200}, cpuSample{idle: 175, total: 300}, 25},
		{cpuSample{idle: 100, total: 200}, cpuSample{idle: 100, total: 200}, 0},
		{cpuSample{idle: 100, total: 200}, cpuSample{idle: 50, total: 150}, 0},
		{cpuSample{idle: 100, total: 200}, cpuSample{idle: 90, total: 210}, 100},
		{cpuSample{idle: 50, total: 100}, cpuSample{idle: 90, total: 120}, 0},
	}
	for _, c := range cases {
		if got := cpuBusyPercent(c.first, c.second); got != c.want {
			t.Errorf("cpuBusyPercent(%+v, %+v) = %v, want %v", c.first, c.second, got, c.want)
		}
	}
}
