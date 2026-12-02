// Package pathcompat resolves rebranded paths with legacy fallbacks.
package pathcompat

import "os"

// ResolveDir returns newPath when it exists as a directory, or when the
// legacy directory does not exist. It returns legacyPath and legacy=true
// when only the legacy directory exists.
func ResolveDir(newPath, legacyPath string) (path string, legacy bool) {
	if isDir(newPath) {
		return newPath, false
	}
	if isDir(legacyPath) {
		return legacyPath, true
	}
	return newPath, false
}

// ResolveFile returns newPath when it exists, or legacyPath when only the
// legacy file exists.
func ResolveFile(newPath, legacyPath string) (path string, legacy bool) {
	if exists(newPath) {
		return newPath, false
	}
	if exists(legacyPath) {
		return legacyPath, true
	}
	return newPath, false
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
