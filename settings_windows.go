//go:build windows

package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

const (
	appID              = "HelloCodexSplash"
	defaultDisplayName = "codex"
	defaultCodexAUMID  = "OpenAI.Codex_2p2nqsd0c76g0!App"
	runRegistryKeyPath = `Software\Microsoft\Windows\CurrentVersion\Run`
)

// Settings stores persistent user preferences for the Codex splash helper.
type Settings struct {
	Name           string `json:"name"`           // custom greeting name shown after "hello " (empty => "hello!")
	NameSet        bool   `json:"nameSet"`        // distinguishes intentional empty name from unset config
	FontStyle      string `json:"fontStyle"`      // "autograph" (default), "whisper", "cursive", or "apple"
	Mascot         string `json:"mascot"`         // "codex" or "cloud"
	FastMode       bool   `json:"fastMode"`       // 1.45x speed when true
	TriggerOnFocus bool   `json:"triggerOnFocus"` // optional: false by default (only launch/reopen triggers)
	AutoStart      bool   `json:"autoStart"`      // launch silently on Windows sign-in
	CodexAUMID     string `json:"codexAUMID"`     // MSIX AppUserModelID for OpenAI Codex
}

func defaultSettings() Settings {
	return Settings{
		Name:           defaultDisplayName,
		NameSet:        true,
		FontStyle:      "autograph",
		Mascot:         "codex",
		FastMode:       false,
		TriggerOnFocus: false,
		AutoStart:      false,
		CodexAUMID:     defaultCodexAUMID,
	}
}

func sanitizeName(raw string) string {
	s := strings.TrimSpace(raw)
	runes := []rune(s)
	if len(runes) > 20 {
		s = string(runes[:20])
	}
	return s
}

func formatGreeting(name string) string {
	n := sanitizeName(name)
	if n == "" {
		return "hello!"
	}
	lower := strings.ToLower(n)
	for _, p := range []string{"你好", "您好", "哈喽", "嗨", "早安", "早上好", "下午好", "晚上好", "欢迎", "hello", "hi ", "hey ", "welcome"} {
		if strings.HasPrefix(lower, p) {
			if strings.HasSuffix(n, "!") || strings.HasSuffix(n, "！") {
				return n
			}
			return n + "！"
		}
	}
	return "hello " + n + "!"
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
		// Unmarshal over defaults so new boolean fields keep sensible defaults on upgrade.
		_ = json.Unmarshal(data, &cfg)
		if !cfg.NameSet && cfg.Name == "" {
			cfg.Name = defaultDisplayName
			cfg.NameSet = true
		}
	}
	cfg.Name = sanitizeName(cfg.Name)
	if cfg.FontStyle == "signature" {
		cfg.FontStyle = "whisper"
	}
	if cfg.FontStyle != "autograph" && cfg.FontStyle != "whisper" && cfg.FontStyle != "cursive" && cfg.FontStyle != "apple" {
		cfg.FontStyle = "autograph"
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

// saveSettings persists settings atomically under %APPDATA%\HelloCodexSplash.
func saveSettings(cfg Settings) {
	cfg.Name = sanitizeName(cfg.Name)
	cfg.NameSet = true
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
