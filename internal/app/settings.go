package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
)

type Settings struct {
	Agent       string   `json:"agent"` // claude or codex
	ClaudePath  string   `json:"claudePath"`
	CodexPath   string   `json:"codexPath"`
	ClaudeModel string   `json:"claudeModel"`
	CodexModel  string   `json:"codexModel"`
	AllowShell  bool     `json:"allowShell"` // let agents run commands other than offcut
	ProxyURL    string   `json:"proxyUrl"`   // API proxy the agents talk to, instead of their own login
	ProxyKey    string   `json:"proxyKey"`
	Theme       string   `json:"theme"`    // light, dark, or empty to follow the desktop
	Advanced    bool     `json:"advanced"` // show every control, not only the everyday ones
	Started     bool     `json:"started"`  // the getting started list was finished or closed
	Recents     []string `json:"recents"`
}

var setMu sync.Mutex

func ConfigDir() string {
	d, err := os.UserConfigDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "offcut")
}

func LoadSettings() Settings {
	setMu.Lock()
	defer setMu.Unlock()
	return load()
}

func load() Settings {
	s := Settings{Agent: "claude"}
	if b, err := os.ReadFile(filepath.Join(ConfigDir(), "settings.json")); err == nil {
		_ = json.Unmarshal(b, &s)
	}
	if s.Agent != "codex" {
		s.Agent = "claude"
	}
	if s.Recents == nil {
		s.Recents = []string{}
	}
	return s
}

func UpdateSettings(f func(*Settings)) (Settings, error) {
	setMu.Lock()
	defer setMu.Unlock()
	s := load()
	f(&s)
	if err := os.MkdirAll(ConfigDir(), 0o700); err != nil {
		return s, err
	}
	b, _ := json.MarshalIndent(s, "", " ")
	p := filepath.Join(ConfigDir(), "settings.json")
	if err := os.WriteFile(p+".tmp", b, 0o600); err != nil { // may hold a proxy key
		return s, err
	}
	return s, os.Rename(p+".tmp", p)
}

func remember(dir string) {
	_, _ = UpdateSettings(func(s *Settings) {
		s.Recents = slices.DeleteFunc(s.Recents, func(x string) bool { return x == dir })
		s.Recents = append([]string{dir}, s.Recents...)
		if len(s.Recents) > 12 {
			s.Recents = s.Recents[:12]
		}
	})
}
