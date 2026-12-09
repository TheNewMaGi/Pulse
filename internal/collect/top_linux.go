//go:build linux

package collect

import (
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const userHZ = 100 // USER_HZ on every normal Linux build

var topState struct {
	mu    sync.Mutex
	at    time.Time
	prev  map[int]uint64
	last  []Proc
	memTS time.Time
	mem   float64
}

// Top returns the n processes with the most CPU use. CPU is the share of one
// core since the previous call, so the first call shows 0. The list is cached
// for 2 seconds: /proc is read at most twice a second.
func Top(n int) []Proc {
	topState.mu.Lock()
	defer topState.mu.Unlock()

	now := time.Now()
	if !topState.at.IsZero() && now.Sub(topState.at) < 2*time.Second {
		return append([]Proc(nil), topState.last...)
	}
	elapsed := 1.0
	if !topState.at.IsZero() {
		elapsed = now.Sub(topState.at).Seconds()
	}
	if topState.memTS.IsZero() || now.Sub(topState.memTS) > 10*time.Second {
		topState.mem, _, _, _ = Memory()
		topState.memTS = now
	}

	ents, err := os.ReadDir("/proc")
	if err != nil {
		return topState.last
	}
	cur := make(map[int]uint64, len(ents))
	out := make([]Proc, 0, len(ents))
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		b, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		s := string(b)
		open := strings.IndexByte(s, '(')
		close := strings.LastIndexByte(s, ')')
		if open < 0 || close <= open {
			continue
		}
		name := s[open+1 : close]
		f := strings.Fields(s[close+1:])
		if len(f) < 22 {
			continue
		}
		utime, err1 := strconv.ParseUint(f[11], 10, 64)
		stime, err2 := strconv.ParseUint(f[12], 10, 64)
		rss, err3 := strconv.ParseUint(f[21], 10, 64)
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		ticks := utime + stime
		cur[pid] = ticks
		p := Proc{PID: pid, Name: name}
		if prev, ok := topState.prev[pid]; ok && ticks >= prev && elapsed > 0 {
			p.CPU = round2(float64(ticks-prev) / userHZ / elapsed * 100)
		}
		if topState.mem > 0 {
			p.MEM = round2(100 * float64(rss) * float64(os.Getpagesize()) / topState.mem)
		}
		out = append(out, p)
	}

	sort.Slice(out, func(a, b int) bool {
		if out[a].CPU == out[b].CPU {
			return out[a].MEM > out[b].MEM
		}
		return out[a].CPU > out[b].CPU
	})
	if len(out) > n {
		out = out[:n]
	}
	topState.prev = cur
	topState.at = now
	topState.last = out
	return append([]Proc(nil), out...)
}
