//go:build linux

package disk

import (
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

func openTest(path string, create bool) (*os.File, string, error) {
	flags := os.O_RDWR
	if create {
		flags |= os.O_CREATE | os.O_TRUNC
	}
	f, err := os.OpenFile(path, flags|syscall.O_DIRECT, 0o600)
	if err == nil {
		// some filesystems accept O_DIRECT on open but fail on the first I/O; probe it.
		var perr error
		if create {
			_, perr = f.WriteAt(alignedBuf(align, 3), 0)
		} else {
			_, perr = f.ReadAt(alignedBuf(align, 0), 0)
		}
		if perr == nil {
			return f, "O_DIRECT", nil
		}
		f.Close()
	}
	f, err = os.OpenFile(path, flags|syscall.O_DSYNC, 0o600)
	if err != nil {
		return nil, "", err
	}
	return f, "O_DSYNC+fadvise", nil
}

// dropCache asks the kernel to evict the file's pages (matters only for the fallback mode).
func dropCache(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	f.Sync()
	_ = unix.Fadvise(int(f.Fd()), 0, 0, unix.FADV_DONTNEED)
}

func freeBytes(dir string) uint64 {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return 0
	}
	return s.Bavail * uint64(s.Bsize)
}

var fsMagic = map[uint64]string{
	0xEF53: "ext4", 0x58465342: "xfs", 0x9123683E: "btrfs", 0x01021994: "tmpfs", 0x858458f6: "ramfs",
	0x794c7630: "overlay", 0x2fc12fc1: "zfs", 0x6969: "nfs", 0xF2F52010: "f2fs", 0xFF534D42: "cifs",
	0x65735546: "fuse", 0x5346544e: "ntfs", 0x4d44: "vfat", 0xca451a4e: "bcachefs", 0x52654973: "reiserfs",
	0x00c36400: "ceph", 0x9fa0: "proc",
}

func fsType(dir string) string {
	var s syscall.Statfs_t
	if syscall.Statfs(dir, &s) != nil {
		return ""
	}
	// Avoid sign-extension of 32-bit magics >= 0x80000000 on 32-bit Linux.
	magic := uint64(uint32(s.Type))
	if n, ok := fsMagic[magic]; ok {
		return n
	}
	return "0x" + itox(magic)
}

func itox(v uint64) string {
	const h = "0123456789abcdef"
	if v == 0 {
		return "0"
	}
	var b []byte
	for v > 0 {
		b = append([]byte{h[v&15]}, b...)
		v >>= 4
	}
	return string(b)
}
