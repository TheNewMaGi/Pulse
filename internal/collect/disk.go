package collect

import "errors"

// ErrNotSupported is returned when this OS has no reader for the value.
var ErrNotSupported = errors.New("not supported on this OS")

// Disk is the space of the root file system.
type Disk struct {
	Path          string  `json:"path"`
	UsedBytes     float64 `json:"used_bytes"`
	TotalBytes    float64 `json:"total_bytes"`
	Percent       float64 `json:"percent"`
	InodesUsed    float64 `json:"inodes_used"`
	InodesTotal   float64 `json:"inodes_total"`
	InodesPercent float64 `json:"inodes_percent"`
}

// Proc is one process in the top list. CPU is a share of one core, MEM is a
// share of total memory.
type Proc struct {
	PID  int     `json:"pid"`
	Name string  `json:"name"`
	CPU  float64 `json:"cpu"`
	MEM  float64 `json:"mem"`
}

func percent(part, whole float64) float64 {
	if whole <= 0 {
		return 0
	}
	return round2(100 * part / whole)
}
