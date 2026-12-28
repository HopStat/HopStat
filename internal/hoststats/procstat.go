package hoststats

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// cpuSample holds cumulative CPU ticks from the aggregate "cpu" line of /proc/stat.
type cpuSample struct {
	idle  uint64
	total uint64
}

// /proc/stat columns: cpu user nice system idle iowait irq softirq steal guest guest_nice.
// guest and guest_nice are already included in user and nice, so only the first eight
// counters contribute to the total.
const (
	procStatIdle   = 4
	procStatIOWait = 5
	procStatLast   = 8
)

func parseCPUSample(r io.Reader) (cpuSample, error) {
	scanner := bufio.NewScanner(r)
	if !scanner.Scan() {
		if err := scanner.Err(); err != nil {
			return cpuSample{}, fmt.Errorf("read /proc/stat: %w", err)
		}
		return cpuSample{}, fmt.Errorf("read /proc/stat: empty")
	}
	fields := strings.Fields(scanner.Text())
	if len(fields) < 5 || fields[0] != "cpu" {
		return cpuSample{}, fmt.Errorf("unexpected /proc/stat cpu line")
	}

	var sample cpuSample
	for i := 1; i < len(fields) && i <= procStatLast; i++ {
		v, err := strconv.ParseUint(fields[i], 10, 64)
		if err != nil {
			return cpuSample{}, fmt.Errorf("parse /proc/stat: %w", err)
		}
		sample.total += v
		// iowait is idle time spent waiting on I/O, not CPU work.
		if i == procStatIdle || i == procStatIOWait {
			sample.idle += v
		}
	}
	return sample, nil
}

func cpuBusyPercent(first, second cpuSample) float64 {
	if second.total <= first.total {
		return 0
	}
	totalDelta := float64(second.total - first.total)
	// iowait can move backwards on some kernels.
	idleDelta := 0.0
	if second.idle > first.idle {
		idleDelta = float64(second.idle - first.idle)
	}
	busy := totalDelta - idleDelta
	if busy < 0 {
		busy = 0
	}
	return busy / totalDelta * 100
}
