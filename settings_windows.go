//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

const (
	appID              = "HelloHuahaiCodex"
	defaultCodexAUMID  = "OpenAI.Codex_2p2nqsd0c76g0!App"
	runRegistryKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
)

// Settings stores persistent user preferences for the Codex splash helper.
type Settings struct {
	Mascot     string `json:"mascot"`     // "codex" or "cloud"
	FastMode   bool   `json:"fastMode"`   // 1.45x speed when true
	AutoStart  bool   `json:"autoStart"`  // launch silently on Windows sign-in
	CodexAUMID string `json:"codexAUMID"` // MSIX AppUserModelID for OpenAI Codex
}

func defaultSettings() Settings {
	return Settings{
		Mascot:     "codex",
		FastMode:   false,
		AutoStart:  false,
		CodexAUMID: defaultCodexAUMID,
	}
}

func settingsFilePath() string {
	dir, err := os.UserConfigDir()
	if err != nil || dir == "" {
		dir = os.Getenv("APPDATA")
	}
	return filepath.Join(dir, appID, "settings.json")
}

// loadSettings reads settings from disk and syncs AutoStart with Windows registry.
func loadSettings() Settings {
	cfg := defaultSettings()
	data, err := os.ReadFile(settingsFilePath())
	if err == nil {
		_ = json.Unmarshal(data, &cfg)
	}
	if cfg.Mascot != "codex" && cfg.Mascot != "cloud" {
		cfg.Mascot = "codex"
	}
	if cfg.CodexAUMID == "" {
		cfg.CodexAUMID = defaultCodexAUMID
	}
	cfg.AutoStart = isAutoStartEnabled()
	return cfg
}

// saveSettings persists settings atomically under %APPDATA%\HelloHuahaiCodex.
func saveSettings(cfg Settings) {
	path := settingsFilePath()
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}

func isAutoStartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runRegistryKeyPath, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	val, _, err := k.GetStringValue(appID)
	return err == nil && val != ""
}

// setAutoStart toggles HKCU\...\Run so the tray helper starts quietly on login.
func setAutoStart(enabled bool) error {
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runRegistryKeyPath, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()

	if !enabled {
		err = k.DeleteValue(appID)
		if err == registry.ErrNotExist {
			return nil
		}
		return err
	}

	exePath, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := `"` + exePath + `" --background`
	return k.SetStringValue(appID, cmd)
}
