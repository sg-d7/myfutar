package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testKey = "teszt-kulcs-0123456789"

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestLoadDefaults(t *testing.T) {
	dir := writeConfig(t, `{"apiKey": "  `+testKey+`  "}`)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	want := Config{
		APIKey:       testKey,
		ListenAddr:   DefaultListenAddr,
		WebDir:       DefaultWebDir,
		SettingsFile: DefaultSettingsFile,
		Language:     DefaultLanguage,
		BaseDir:      dir,
	}
	if *cfg != want {
		t.Errorf("got %+v\nwant %+v", *cfg, want)
	}
}

func TestLoadFull(t *testing.T) {
	dir := writeConfig(t, `{
		"apiKey": "`+testKey+`",
		"listenAddr": "127.0.0.1:9000",
		"webDir": "felulet",
		"settingsFile": "adat/beallitas.json",
		"language": "hu"
	}`)
	cfg, err := Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ListenAddr != "127.0.0.1:9000" {
		t.Errorf("ListenAddr = %q", cfg.ListenAddr)
	}
	if got, want := cfg.WebPath(), filepath.Join(dir, "felulet"); got != want {
		t.Errorf("WebPath = %q, várt %q", got, want)
	}
	if got, want := cfg.SettingsPath(), filepath.Join(dir, "adat", "beallitas.json"); got != want {
		t.Errorf("SettingsPath = %q, várt %q", got, want)
	}
}

func TestLoadRelativeDir(t *testing.T) {
	dir := writeConfig(t, `{"apiKey": "`+testKey+`"}`)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chdir(wd) })
	cfg, err := Load(".")
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(cfg.BaseDir) || !filepath.IsAbs(cfg.WebPath()) {
		t.Errorf("abszolút útvonalat vártunk: BaseDir=%q WebPath=%q", cfg.BaseDir, cfg.WebPath())
	}
}

func TestAbsolutePathKept(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "web")
	cfg := &Config{BaseDir: t.TempDir(), WebDir: abs}
	if cfg.WebPath() != abs {
		t.Errorf("WebPath = %q, várt %q", cfg.WebPath(), abs)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		name, content, wantInErr string
	}{
		{"hiányzó apiKey", `{"listenAddr": ":8080"}`, "apiKey"},
		{"üres apiKey", `{"apiKey": "   "}`, "apiKey"},
		{"ismeretlen mező", `{"apiKey": "` + testKey + `", "apikey2": "x"}`, "apikey2"},
		{"elírt mezőnév", `{"apiKey": "` + testKey + `", "listenAdr": ":80"}`, "listenAdr"},
		{"hibás JSON", `{"apiKey": "` + testKey + `",`, "config.json"},
		{"további adat", `{"apiKey": "` + testKey + `"} {}`, "további adat"},
		{"rossz listenAddr", `{"apiKey": "` + testKey + `", "listenAddr": "8080"}`, "listenAddr"},
		{"nem támogatott nyelv", `{"apiKey": "` + testKey + `", "language": "en"}`, "language"},
		{"rossz típus", `{"apiKey": 123}`, "config.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Load(writeConfig(t, tt.content))
			if err == nil {
				t.Fatal("hibát vártunk")
			}
			if !strings.Contains(err.Error(), tt.wantInErr) {
				t.Errorf("a hibában nincs %q: %v", tt.wantInErr, err)
			}
			if strings.Contains(err.Error(), testKey) {
				t.Errorf("a hiba tartalmazza a kulcsot: %v", err)
			}
		})
	}
}

func TestLoadMissingFile(t *testing.T) {
	dir := t.TempDir()
	_, err := Load(dir)
	if err == nil || !strings.Contains(err.Error(), "nem található") {
		t.Fatalf("'nem található' hibát vártunk, jött: %v", err)
	}
}

func TestExeDir(t *testing.T) {
	dir, err := ExeDir()
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(dir) {
		t.Errorf("abszolút útvonalat vártunk: %q", dir)
	}
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		t.Errorf("létező mappát vártunk: %q (%v)", dir, err)
	}
}
