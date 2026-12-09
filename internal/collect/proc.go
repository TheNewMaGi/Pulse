package collect

import (
	"bufio"
	"os"
	"runtime"
	"strconv"
	"strings"
	"time"
)

func readCPUTimes() (cpuTimes, error) {
	f, err := os.Open("/proc/stat")
	if err != nil {
		return cpuTimes{}, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := sc.Text()
		if !strings.HasPrefix(line, "cpu ") {
			continue
		}
		var c cpuTimes
		for i, field := range strings.Fields(line)[1:] {
			v, err := strconv.ParseUint(field, 10, 64)
			if err != nil {
				continue
			}
			c.total += v
			if i == 3 || i == 4 { // idle + iowait
				c.idle += v
			}
		}
		return c, nil
	}
	return cpuTimes{}, sc.Err()
}

type meminfo struct {
	memTotal     uint64
	memAvailable uint64
	swapTotal    uint64
	swapFree     uint64
}

func readMeminfo() (meminfo, error) {
	var m meminfo
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return m, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 {
			continue
		}
		v, err := strconv.ParseUint(fields[1], 10, 64)
		if err != nil {
			continue
		}
		switch strings.TrimSuffix(fields[0], ":") {
		case "MemTotal":
			m.memTotal = v * 1024
		case "MemAvailable":
			m.memAvailable = v * 1024
		case "SwapTotal":
			m.swapTotal = v * 1024
		case "SwapFree":
			m.swapFree = v * 1024
		}
	}
	return m, sc.Err()
}

func readNetDev() (map[string]netCounters, error) {
	f, err := os.Open("/proc/net/dev")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	out := map[string]netCounters{}
	sc := bufio.NewScanner(f)
	line := 0
	for sc.Scan() {
		line++
		if line <= 2 {
			continue
		}
		name, rest, ok := strings.Cut(sc.Text(), ":")
		if !ok {
			continue
		}
		fields := strings.Fields(rest)
		if len(fields) < 9 {
			continue
		}
		rx, err1 := strconv.ParseUint(fields[0], 10, 64)
		tx, err2 := strconv.ParseUint(fields[8], 10, 64)
		if err1 != nil || err2 != nil {
			continue
		}
		out[strings.TrimSpace(name)] = netCounters{rx: rx, tx: tx}
	}
	return out, sc.Err()
}

func readLoad() ([3]float64, error) {
	var l [3]float64
	b, err := os.ReadFile("/proc/loadavg")
	if err != nil {
		return l, err
	}
	for i, field := range strings.Fields(string(b)) {
		if i > 2 {
			break
		}
		if v, err := strconv.ParseFloat(field, 64); err == nil {
			l[i] = v
		}
	}
	return l, nil
}

// Memory returns used and total bytes for memory and swap, using
// MemAvailable as the free part of memory.
func Memory() (memTotal, memUsed, swapTotal, swapUsed float64) {
	mi, err := readMeminfo()
	if err != nil {
		return 0, 0, 0, 0
	}
	memTotal = float64(mi.memTotal)
	memUsed = float64(mi.memTotal - min(mi.memAvailable, mi.memTotal))
	swapTotal = float64(mi.swapTotal)
	swapUsed = float64(mi.swapTotal - min(mi.swapFree, mi.swapTotal))
	return
}

// SystemInfo returns hostname, OS name, uptime and core count.
func SystemInfo() (hostname, osName string, uptime time.Duration, cores int) {
	hostname, _ = os.Hostname()
	cores = runtime.NumCPU()
	osName = readOSRelease()
	uptime = readUptime()
	return hostname, osName, uptime, cores
}

func readOSRelease() string {
	b, err := os.ReadFile("/etc/os-release")
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(b), "\n") {
		if v, ok := strings.CutPrefix(line, "PRETTY_NAME="); ok {
			return strings.Trim(v, `"`)
		}
	}
	return ""
}

// Uptime reads /proc/uptime. The file is small, so a fresh read is cheap.
func Uptime() time.Duration { return readUptime() }

func readUptime() time.Duration {
	b, err := os.ReadFile("/proc/uptime")
	if err != nil {
		return 0
	}
	fields := strings.Fields(string(b))
	if len(fields) == 0 {
		return 0
	}
	sec, err := strconv.ParseFloat(fields[0], 64)
	if err != nil {
		return 0
	}
	return time.Duration(sec * float64(time.Second))
}
