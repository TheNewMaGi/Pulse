//go:build !linux

package collect

// Top returns nothing on systems without /proc.
func Top(n int) []Proc { return nil }
