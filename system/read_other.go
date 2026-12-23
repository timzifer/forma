//go:build !(darwin || linux || freebsd || netbsd || openbsd || dragonfly)

package system

import "os"

// readFile returns the content of a file, which must not be changed. On Windows, a file that
// is mapped into memory could not be replaced, so that it is read.
func readFile(path string) ([]byte, error) { return os.ReadFile(path) }
