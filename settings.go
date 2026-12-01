package main

import (
	"cmp"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
)

// Settings stores persisted user preferences for bwallpaper.
type Settings struct {
	Market          string     `json:"market"`
	Resolution      Resolution `json:"resolution"`
	AutoDaily       bool       `json:"auto_daily"`
	LaunchAtLogin   bool       `json:"launch_at_login,omitzero"`
	LastAppliedDate string     `json:"last_applied_date,omitempty"`
}

// DefaultSettings returns the initial configuration for new installations.
func DefaultSettings() Settings {
	return Settings{
		Market:     "zh-TW",
		Resolution: ResolutionUHD,
		AutoDaily:  true,
	}
}

// LoadSettings reads settings from path, returning DefaultSettings if the file does not exist.
func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return DefaultSettings(), nil
		}
		return DefaultSettings(), fmt.Errorf("read settings: %w", err)
	}
	s := DefaultSettings()
	if err := json.Unmarshal(data, &s); err != nil {
		return DefaultSettings(), fmt.Errorf("decode settings: %w", err)
	}
	s.Market = cmp.Or(s.Market, "zh-TW")
	s.Resolution = cmp.Or(s.Resolution, ResolutionUHD)
	return s, nil
}

// SaveSettings writes settings atomically to path.
func SaveSettings(path string, s Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create settings dir: %w", err)
	}
	data, err := json.Marshal(s)
	if err != nil {
		return fmt.Errorf("encode settings: %w", err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return fmt.Errorf("write settings: %w", err)
	}
	return nil
}
