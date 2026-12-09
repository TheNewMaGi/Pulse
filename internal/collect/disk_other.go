//go:build !linux

package collect

// DiskUsage is empty on systems without statfs.
func DiskUsage() (Disk, error) { return Disk{}, ErrNotSupported }
