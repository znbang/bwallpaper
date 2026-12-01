//go:build windows

package main

import (
	"fmt"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	spiSetDeskWallpaper = 0x0014
	spiGetDeskWallpaper = 0x0073
	spifUpdateIniFile   = 0x01
	spifSendChange      = 0x02
)

var (
	user32DLL              = windows.NewLazySystemDLL("user32.dll")
	procSystemParametersIn = user32DLL.NewProc("SystemParametersInfoW")
)

// SetDesktopWallpaper sets the Windows desktop wallpaper to imagePath.
func SetDesktopWallpaper(imagePath string) error {
	absPath, err := filepath.Abs(imagePath)
	if err != nil {
		return fmt.Errorf("resolve wallpaper path: %w", err)
	}
	ptr, err := windows.UTF16PtrFromString(absPath)
	if err != nil {
		return fmt.Errorf("encode wallpaper path: %w", err)
	}

	r1, _, lastErr := procSystemParametersIn.Call(
		uintptr(spiSetDeskWallpaper),
		0,
		uintptr(unsafe.Pointer(ptr)),
		uintptr(spifUpdateIniFile|spifSendChange),
	)
	if r1 == 0 {
		return fmt.Errorf("SystemParametersInfoW(SPI_SETDESKWALLPAPER) failed: %w", lastErr)
	}
	return nil
}

// GetDesktopWallpaper returns the current Windows desktop wallpaper path.
func GetDesktopWallpaper() (string, error) {
	buf := make([]uint16, windows.MAX_PATH)
	r1, _, lastErr := procSystemParametersIn.Call(
		uintptr(spiGetDeskWallpaper),
		uintptr(len(buf)),
		uintptr(unsafe.Pointer(&buf[0])),
		0,
	)
	if r1 == 0 {
		return "", fmt.Errorf("SystemParametersInfoW(SPI_GETDESKWALLPAPER) failed: %w", lastErr)
	}
	return windows.UTF16ToString(buf), nil
}
