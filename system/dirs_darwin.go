package system

import (
	"os"
	"path/filepath"
)

// platformDirs returns the font directories of macOS: the system's, the
// machine's and the user's.
func platformDirs() []string {
	dirs := []string{"/System/Library/Fonts", "/Library/Fonts"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "Library", "Fonts"))
	}
	// Fonts that macOS gets when they are needed, those for Chinese among them.
	assets, _ := filepath.Glob("/System/Library/AssetsV2/com_apple_MobileAsset_Font*")
	return append(dirs, assets...)
}
