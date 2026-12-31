//go:build !windows

package h5p

// reparseTag returns 0: only Windows has reparse points.
func reparseTag(string) uint32 { return 0 }
