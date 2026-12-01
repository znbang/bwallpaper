//go:build !windows

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"runtime"
)

// SetDesktopWallpaper sets the desktop wallpaper on non-Windows platforms where supported.
func SetDesktopWallpaper(imagePath string) error {
	absPath, err := filepath.Abs(imagePath)
	if err != nil {
		return fmt.Errorf("resolve wallpaper path: %w", err)
	}
	if runtime.GOOS == "darwin" {
		script := fmt.Sprintf(`tell application "System Events" to tell every desktop to set picture to %q`, absPath)
		if out, err := exec.Command("osascript", "-e", script).CombinedOutput(); err != nil {
			return fmt.Errorf("osascript set wallpaper failed: %w (%s)", err, string(out))
		}
		return nil
	}
	return fmt.Errorf("setting desktop wallpaper is not supported on %s", runtime.GOOS)
}

// GetDesktopWallpaper returns an empty path on non-Windows platforms.
func GetDesktopWallpaper() (string, error) {
	return "", fmt.Errorf("reading desktop wallpaper is not supported on %s", runtime.GOOS)
}
