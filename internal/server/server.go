// Package server a webszerver: statikus felület a web mappából és JSON API.
package server

import (
	"context"
	"encoding/json"
	"errors"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"myfutar/internal/board"
	"myfutar/internal/futar"
	"myfutar/internal/settings"
)

// BoardSource a kijelző adatai (a *board.Board megfelel neki).
type BoardSource interface {
	Get() board.View
	Invalidate()
}

// Searcher megállókeresés (a *futar.Client megfelel neki).
type Searcher interface {
	SearchStops(ctx context.Context, query string) ([]futar.Stop, error)
}

// Options a szerver függőségei.
type Options struct {
	WebDir   string          // a felület mappája
	Settings *settings.Store // settings.json
	Board    BoardSource
	Search   Searcher
	// Deny azok a fájlok, amelyeket semmilyen útvonalon nem szabad kiszolgálni
	// (config.json, settings.json), akkor sem, ha a WebDir-en belül vannak.
	Deny []string
	// LANURLs a szerver címei a helyi hálózaton (pl. "http://192.168.1.10:8080"),
	// hogy a felület telefonról is használható címet mutathasson.
	LANURLs []string
	Logf    func(format string, args ...any)
}

// Info a /api/info válasza.
type Info struct {
	LANURLs []string `json:"lanUrls"`
}

// Korlátok.
const (
	maxSettingsBody = 64 << 10
	minQueryLen     = 2
	maxQueryLen     = 100
	searchTimeout   = 10 * time.Second
)

type server struct {
	opt  Options
	deny []string
}

// New a szerver HTTP kezelőjét adja.
func New(opt Options) http.Handler {
	if opt.Logf == nil {
		opt.Logf = func(string, ...any) {}
	}
	s := &server{opt: opt}
	for _, d := range opt.Deny {
		if abs, err := filepath.Abs(d); err == nil {
			s.deny = append(s.deny, abs)
		}
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/board", s.handleBoard)
	mux.HandleFunc("GET /api/settings", s.handleGetSettings)
	mux.HandleFunc("PUT /api/settings", s.handlePutSettings)
	mux.HandleFunc("GET /api/stops/search", s.handleSearch)
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, r *http.Request) {
		urls := s.opt.LANURLs
		if urls == nil {
			urls = []string{}
		}
		writeJSON(w, http.StatusOK, Info{LANURLs: urls})
	})
	mux.HandleFunc("GET /api/", func(w http.ResponseWriter, r *http.Request) {
		writeError(w, http.StatusNotFound, "Ismeretlen API útvonal.")
	})
	mux.HandleFunc("GET /settings", func(w http.ResponseWriter, r *http.Request) {
		s.serveFile(w, r, "/settings.html")
	})
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		s.serveFile(w, r, r.URL.Path)
	})
	return securityHeaders(mux)
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// serveFile egy fájlt szolgál ki a WebDir-ből. Tiltott: kilépés a mappából,
// pont-fájlok és -mappák, könyvtárlista, valamint a Deny listán lévő fájlok.
func (s *server) serveFile(w http.ResponseWriter, r *http.Request, urlPath string) {
	name := path.Clean("/" + urlPath)
	if name == "/" {
		name = "/index.html"
	}
	for _, seg := range strings.Split(name, "/") {
		if strings.HasPrefix(seg, ".") {
			http.NotFound(w, r)
			return
		}
	}
	full := filepath.Join(s.opt.WebDir, filepath.FromSlash(name))
	if s.denied(full) {
		http.NotFound(w, r)
		return
	}

	f, err := http.Dir(s.opt.WebDir).Open(name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		http.NotFound(w, r)
		return
	}
	// A felület módosítása után elég a böngészőt frissíteni.
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, info.Name(), info.ModTime(), f)
}

func (s *server) denied(full string) bool {
	abs, err := filepath.Abs(full)
	if err != nil {
		return true
	}
	for _, d := range s.deny {
		if strings.EqualFold(abs, d) { // Windowson a kis- és nagybetű nem számít
			return true
		}
		if a, err := os.Stat(abs); err == nil {
			if b, err := os.Stat(d); err == nil && os.SameFile(a, b) {
				return true
			}
		}
	}
	return false
}

func (s *server) handleBoard(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.opt.Board.Get())
}

func (s *server) handleGetSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.opt.Settings.Get())
}

func (s *server) handlePutSettings(w http.ResponseWriter, r *http.Request) {
	// A JSON tartalomtípus egyben CSRF elleni védelem: más oldalról csak CORS
	// előzetes kérés után küldhető, amit a szerver nem engedélyez.
	if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "A kérés tartalma JSON kell legyen.")
		return
	}
	body := http.MaxBytesReader(w, r.Body, maxSettingsBody)
	in, err := settings.Decode(body)
	if err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeError(w, http.StatusRequestEntityTooLarge, "A kérés túl nagy.")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.opt.Settings.Save(in)
	if err != nil {
		s.opt.Logf("beállítások mentése: %v", err)
		writeError(w, http.StatusInternalServerError, "A beállítások mentése nem sikerült.")
		return
	}
	s.opt.Board.Invalidate()
	writeJSON(w, http.StatusOK, saved)
}

// StopResult egy keresési találat a felületnek.
type StopResult struct {
	ID     string   `json:"id"`
	Name   string   `json:"name"`
	Routes []string `json:"routes"`
	Group  bool     `json:"group"` // gyűjtőazonosító (pl. BKK_CS…): a csomópont összes megállója
}

func (s *server) handleSearch(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if len([]rune(q)) < minQueryLen {
		writeJSON(w, http.StatusOK, []StopResult{})
		return
	}
	if len([]rune(q)) > maxQueryLen {
		writeError(w, http.StatusBadRequest, "Túl hosszú keresés.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), searchTimeout)
	defer cancel()
	stops, err := s.opt.Search.SearchStops(ctx, q)
	if err != nil {
		s.opt.Logf("megállókeresés (%q): %v", q, err)
		writeError(w, http.StatusBadGateway, "A keresés nem sikerült, próbáld újra később.")
		return
	}
	out := make([]StopResult, 0, len(stops))
	for _, st := range stops {
		routes := st.Routes
		if routes == nil {
			routes = []string{}
		}
		out = append(out, StopResult{ID: st.ID, Name: st.Name, Routes: routes, Group: isGroupID(st.ID)})
	}
	writeJSON(w, http.StatusOK, out)
}

func isGroupID(id string) bool {
	_, local, ok := strings.Cut(id, "_")
	return ok && strings.HasPrefix(local, "CS")
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}
