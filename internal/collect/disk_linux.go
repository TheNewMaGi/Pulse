//go:build linux

package collect

import "syscall"

// DiskUsage reads the space of the root file system from statfs.
func DiskUsage() (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs("/", &st); err != nil {
		return Disk{}, err
	}
	bs := float64(st.Bsize)
	total := float64(st.Blocks) * bs
	used := float64(st.Blocks-st.Bfree) * bs
	d := Disk{Path: "/", TotalBytes: total, UsedBytes: used, Percent: percent(used, total)}
	if st.Files > 0 {
		d.InodesTotal = float64(st.Files)
		d.InodesUsed = float64(st.Files - st.Ffree)
		d.InodesPercent = percent(d.InodesUsed, d.InodesTotal)
	}
	return d, nil
}
