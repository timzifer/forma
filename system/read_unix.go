//go:build darwin || linux || freebsd || netbsd || openbsd || dragonfly

package system

import (
	"os"
	"syscall"
)

// large is the size from which on files are mapped into memory.
const large = 1 << 22

// readFile returns the content of a file, which must not be changed. Of a large one,
// the system reads only what is used: the emoji of macOS are some 200 MB, and those of a
// message are a small part of it. As fonts stay in memory anyway, it is never unmapped.
func readFile(path string) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Mode().IsRegular() && info.Size() >= large && int64(int(info.Size())) == info.Size() {
		if b, err := syscall.Mmap(int(f.Fd()), 0, int(info.Size()), syscall.PROT_READ, syscall.MAP_PRIVATE); err == nil {
			return b, nil
		}
	}
	return os.ReadFile(path)
}
