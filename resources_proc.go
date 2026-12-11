//go:build !windows

package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

const defaultClockTicks = 100

func detectClockTicks() float64 {
	out, err := newChildCommand("getconf", "CLK_TCK").Output()
	if err == nil {
		if n, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64); err == nil && n > 0 {
			return n
		}
	}
	return defaultClockTicks
}

func readProcCounters(pid int) (uint64, uint64, error) {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return 0, 0, err
	}
	s := string(b)
	closeIdx := strings.LastIndex(s, ")")
	if closeIdx < 0 || closeIdx+2 >= len(s) {
		return 0, 0, fmt.Errorf("invalid /proc stat")
	}
	fields := strings.Fields(s[closeIdx+2:])
	if len(fields) <= 12 {
		return 0, 0, fmt.Errorf("short /proc stat")
	}
	utime, err1 := strconv.ParseUint(fields[11], 10, 64)
	stime, err2 := strconv.ParseUint(fields[12], 10, 64)
	if err1 != nil || err2 != nil {
		return 0, 0, fmt.Errorf("invalid cpu counters")
	}

	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, 0, err
	}
	var rss uint64
	for _, line := range strings.Split(string(status), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			f := strings.Fields(line)
			if len(f) >= 2 {
				kb, _ := strconv.ParseUint(f[1], 10, 64)
				rss = kb * 1024
			}
			break
		}
	}
	return utime + stime, rss, nil
}
