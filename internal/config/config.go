// Package config a kézzel szerkesztett config.json beolvasása.
package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strings"
)

// FileName a konfigurációs fájl neve az alapmappában.
const FileName = "config.json"

// Config az indításkor olvasott beállítások.
type Config struct {
	APIKey       string `json:"apiKey"`
	ListenAddr   string `json:"listenAddr"`
	WebDir       string `json:"webDir"`
	SettingsFile string `json:"settingsFile"`
	Language     string `json:"language"`

	// BaseDir az a mappa, amelyhez a relatív útvonalak viszonyulnak (az exe mappája).
	BaseDir string `json:"-"`
}

// Alapértékek a hiányzó mezőkhöz.
const (
	DefaultListenAddr   = ":8080"
	DefaultWebDir       = "web"
	DefaultSettingsFile = "settings.json"
	DefaultLanguage     = "hu"
)

// ExeDir a futó program mappáját adja vissza.
func ExeDir() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("a program helye nem állapítható meg: %w", err)
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	return filepath.Dir(exe), nil
}

// Load beolvassa a dir mappában lévő config.json-t, kitölti az alapértékeket és ellenőriz.
// A hibaüzenetek soha nem tartalmazzák az API-kulcsot.
func Load(dir string) (*Config, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("érvénytelen mappa %q: %w", dir, err)
	}
	path := filepath.Join(abs, FileName)
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("nem található a %s: %s", FileName, path)
	}
	if err != nil {
		return nil, fmt.Errorf("a %s nem olvasható: %w", FileName, err)
	}

	cfg, err := parse(raw)
	if err != nil {
		return nil, fmt.Errorf("hibás %s (%s): %w", FileName, path, err)
	}
	cfg.BaseDir = abs
	return cfg, nil
}

func parse(raw []byte) (*Config, error) {
	var cfg Config
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&cfg); err != nil {
		return nil, err
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return nil, errors.New("a JSON objektum után további adat van")
	}

	cfg.APIKey = strings.TrimSpace(cfg.APIKey)
	if cfg.ListenAddr == "" {
		cfg.ListenAddr = DefaultListenAddr
	}
	if cfg.WebDir == "" {
		cfg.WebDir = DefaultWebDir
	}
	if cfg.SettingsFile == "" {
		cfg.SettingsFile = DefaultSettingsFile
	}
	if cfg.Language == "" {
		cfg.Language = DefaultLanguage
	}

	if cfg.APIKey == "" {
		return nil, errors.New("hiányzik az apiKey")
	}
	if _, _, err := net.SplitHostPort(cfg.ListenAddr); err != nil {
		return nil, fmt.Errorf("érvénytelen listenAddr %q (példa: \":8080\")", cfg.ListenAddr)
	}
	if cfg.Language != "hu" {
		return nil, fmt.Errorf("nem támogatott language %q (jelenleg csak \"hu\")", cfg.Language)
	}
	return &cfg, nil
}

// WebPath a felület mappájának teljes útvonala.
func (c *Config) WebPath() string { return c.resolve(c.WebDir) }

// SettingsPath a settings.json teljes útvonala.
func (c *Config) SettingsPath() string { return c.resolve(c.SettingsFile) }

func (c *Config) resolve(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(c.BaseDir, p)
}
