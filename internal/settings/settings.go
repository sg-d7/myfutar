// Package settings a felületről szerkeszthető beállítások (settings.json) kezelése.
package settings

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

// Stop egy kijelzett megálló.
type Stop struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Label string `json:"label"` // saját felirat; üres esetén a Name látszik
}

// Settings a kijelző beállításai.
type Settings struct {
	Title          string `json:"title"`
	RefreshSeconds int    `json:"refreshSeconds"`
	MinutesAfter   int    `json:"minutesAfter"`
	MaxDepartures  int    `json:"maxDepartures"`
	Stops          []Stop `json:"stops"`
}

// Határok.
const (
	MinRefresh, MaxRefresh             = 15, 300
	MinMinutesAfter, MaxMinutesAfter   = 10, 180
	MinMaxDepartures, MaxMaxDepartures = 1, 20
	MaxStops                           = 12
	MaxTitleLen                        = 60
	MaxNameLen                         = 100
	MaxLabelLen                        = 60
)

var stopIDPattern = regexp.MustCompile(`^[A-Z]+_[A-Za-z0-9]+$`)

// Default az alapbeállítás (üres megállólista).
func Default() Settings {
	return Settings{
		RefreshSeconds: 30,
		MinutesAfter:   60,
		MaxDepartures:  6,
		Stops:          []Stop{},
	}
}

// Decode JSON-ból olvas beállítást: a hiányzó mezők alapértéket kapnak, az ismeretlen
// mező hiba. Az eredmény normalizált és ellenőrzött.
func Decode(r io.Reader) (Settings, error) {
	raw, err := io.ReadAll(r)
	if err != nil {
		return Settings{}, fmt.Errorf("olvasási hiba: %w", err)
	}
	// A JSON dekódoló az érvénytelen bájtokat csendben U+FFFD-re cserélné.
	if !utf8.Valid(raw) {
		return Settings{}, errors.New("hibás karakterkódolás: a szöveg UTF-8 kell legyen")
	}
	s := Default()
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&s); err != nil {
		return Settings{}, fmt.Errorf("hibás JSON: %w", err)
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return Settings{}, errors.New("hibás JSON: az objektum után további adat van")
	}
	s = s.Normalized()
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	return s, nil
}

// Normalized levágja a szövegek szélén lévő szóközöket, és a nil listát üresre cseréli.
func (s Settings) Normalized() Settings {
	s.Title = strings.TrimSpace(s.Title)
	stops := make([]Stop, len(s.Stops))
	for i, st := range s.Stops {
		stops[i] = Stop{
			ID:    strings.TrimSpace(st.ID),
			Name:  strings.TrimSpace(st.Name),
			Label: strings.TrimSpace(st.Label),
		}
	}
	s.Stops = stops
	return s
}

// Validate ellenőrzi az értékeket; az összes hibát egyszerre, magyarul adja vissza.
func (s Settings) Validate() error {
	var errs []error
	add := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if utf8.RuneCountInString(s.Title) > MaxTitleLen {
		add("a cím legfeljebb %d karakter lehet", MaxTitleLen)
	}
	if s.RefreshSeconds < MinRefresh || s.RefreshSeconds > MaxRefresh {
		add("a frissítési idő %d és %d másodperc között lehet", MinRefresh, MaxRefresh)
	}
	if s.MinutesAfter < MinMinutesAfter || s.MinutesAfter > MaxMinutesAfter {
		add("az időablak %d és %d perc között lehet", MinMinutesAfter, MaxMinutesAfter)
	}
	if s.MaxDepartures < MinMaxDepartures || s.MaxDepartures > MaxMaxDepartures {
		add("az indulások száma %d és %d között lehet", MinMaxDepartures, MaxMaxDepartures)
	}
	if len(s.Stops) > MaxStops {
		add("legfeljebb %d megálló választható", MaxStops)
	}
	seen := make(map[string]bool, len(s.Stops))
	for i, st := range s.Stops {
		n := i + 1
		switch {
		case !stopIDPattern.MatchString(st.ID):
			add("%d. megálló: érvénytelen azonosító %q", n, st.ID)
		case seen[st.ID]:
			add("%d. megálló: a %s már szerepel a listában", n, st.ID)
		}
		seen[st.ID] = true
		if st.Name == "" {
			add("%d. megálló: hiányzik a név", n)
		}
		if utf8.RuneCountInString(st.Name) > MaxNameLen {
			add("%d. megálló: a név legfeljebb %d karakter lehet", n, MaxNameLen)
		}
		if utf8.RuneCountInString(st.Label) > MaxLabelLen {
			add("%d. megálló: a felirat legfeljebb %d karakter lehet", n, MaxLabelLen)
		}
	}
	return errors.Join(errs...)
}

// Clone mély másolatot ad.
func (s Settings) Clone() Settings {
	s.Stops = append([]Stop{}, s.Stops...)
	return s
}

// Store a settings.json fájl párhuzamos használatra biztonságos kezelője.
type Store struct {
	path string
	mu   sync.RWMutex
	cur  Settings
}

// Open betölti a fájlt. Ha nem létezik, az alapbeállítással indul (a fájlt nem hozza
// létre). Hibás fájl esetén hibát ad, hogy ne íródjon felül csendben.
func Open(path string) (*Store, error) {
	st := &Store{path: path, cur: Default()}
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, fmt.Errorf("a %s nem olvasható: %w", path, err)
	}
	defer f.Close()
	s, err := Decode(f)
	if err != nil {
		return nil, fmt.Errorf("hibás %s: %w", path, err)
	}
	st.cur = s
	return st, nil
}

// Path a fájl útvonala.
func (st *Store) Path() string { return st.path }

// Get a jelenlegi beállítások másolata.
func (st *Store) Get() Settings {
	st.mu.RLock()
	defer st.mu.RUnlock()
	return st.cur.Clone()
}

// Save normalizál, ellenőriz és atomikusan fájlba ír. Hiba esetén sem a fájl,
// sem a memóriában lévő érték nem változik. A mentett értéket adja vissza.
func (st *Store) Save(s Settings) (Settings, error) {
	s = s.Normalized()
	if err := s.Validate(); err != nil {
		return Settings{}, err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return Settings{}, err
	}
	data = append(data, '\n')

	st.mu.Lock()
	defer st.mu.Unlock()
	if err := writeAtomic(st.path, data); err != nil {
		return Settings{}, fmt.Errorf("a beállítások mentése sikertelen: %w", err)
	}
	st.cur = s
	return s.Clone(), nil
}

// writeAtomic ideiglenes fájlba ír ugyanabban a mappában, majd átnevezi, így
// félbeszakadt mentés után sem marad sérült fájl.
func writeAtomic(path string, data []byte) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			tmp.Close()
			os.Remove(tmp.Name())
		}
	}()
	if _, err = io.Copy(tmp, bytes.NewReader(data)); err != nil {
		return err
	}
	if err = tmp.Sync(); err != nil {
		return err
	}
	if err = tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
