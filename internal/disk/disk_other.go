//go:build !linux && !darwin

package disk

import "os"

func openTest(path string, create bool) (*os.File, string, error) {
	flags := os.O_RDWR | os.O_SYNC
	if create {
		flags |= os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags, 0o600)
	return f, "O_SYNC", err
}
func dropCache(string)        {}
func freeBytes(string) uint64 { return 0 }
func fsType(string) string    { return "" }
