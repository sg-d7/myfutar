package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"myfutar/internal/board"
	"myfutar/internal/futar"
	"myfutar/internal/settings"
)

const testKey = "teszt-kulcs-0123456789"

type fakeBoard struct {
	view        board.View
	invalidated int
}

func (b *fakeBoard) Get() board.View { return b.view }
func (b *fakeBoard) Invalidate()     { b.invalidated++ }

type fakeSearch struct {
	stops []futar.Stop
	err   error
	query string
}

func (f *fakeSearch) SearchStops(ctx context.Context, q string) ([]futar.Stop, error) {
	f.query = q
	return f.stops, f.err
}

type env struct {
	srv          *httptest.Server
	base         string // a config.json mappája (a web mappa szülője)
	settingsPath string
	store        *settings.Store
	board        *fakeBoard
	search       *fakeSearch
	logs         []string
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// newEnv a valódi elrendezést utánozza: base/config.json, base/settings.json, base/web/...
// Ha webInBase igaz, a web mappa maga a base (hibás beállítás, a Deny listának kell védenie).
func newEnv(t *testing.T, webInBase bool) *env {
	t.Helper()
	base := t.TempDir()
	web := filepath.Join(base, "web")
	if webInBase {
		web = base
	}
	write(t, filepath.Join(base, "config.json"), `{"apiKey":"`+testKey+`"}`)
	write(t, filepath.Join(web, "index.html"), "<h1>monitor</h1>")
	write(t, filepath.Join(web, "settings.html"), "<h1>beállítások</h1>")
	write(t, filepath.Join(web, "style.css"), "body{}")
	write(t, filepath.Join(web, ".secret"), "titok")
	write(t, filepath.Join(web, "sub", "a.js"), "1")

	e := &env{base: base, settingsPath: filepath.Join(base, "settings.json"),
		board: &fakeBoard{}, search: &fakeSearch{}}
	write(t, e.settingsPath, `{"title":"Otthon"}`)
	var err error
	if e.store, err = settings.Open(e.settingsPath); err != nil {
		t.Fatal(err)
	}
	e.board.view = board.View{Title: "Otthon", RefreshSeconds: 30, Stops: []board.StopView{}}
	h := New(Options{
		WebDir:   web,
		Settings: e.store,
		Board:    e.board,
		Search:   e.search,
		Deny:     []string{filepath.Join(base, "config.json"), e.settingsPath},
		Logf: func(f string, a ...any) {
			e.logs = append(e.logs, f)
		},
	})
	e.srv = httptest.NewServer(h)
	t.Cleanup(e.srv.Close)
	return e
}

// rawGet nyers útvonallal kér (a Go kliens nem normalizálja a ../ részeket).
func (e *env) rawGet(t *testing.T, rawPath string) (int, string) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, e.srv.URL, nil)
	if err != nil {
		t.Fatal(err)
	}
	req.URL.Opaque = rawPath
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func (e *env) do(t *testing.T, method, path, ctype, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, e.srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func TestStaticFiles(t *testing.T) {
	e := newEnv(t, false)
	tests := []struct{ path, want, ctype string }{
		{"/", "<h1>monitor</h1>", "text/html"},
		{"/index.html", "<h1>monitor</h1>", "text/html"},
		{"/settings", "<h1>beállítások</h1>", "text/html"},
		{"/style.css", "body{}", "text/css"},
		{"/sub/a.js", "1", "javascript"},
	}
	for _, tt := range tests {
		resp, body := e.do(t, "GET", tt.path, "", "")
		if resp.StatusCode != 200 || body != tt.want {
			t.Errorf("%s: %d %q", tt.path, resp.StatusCode, body)
		}
		if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, tt.ctype) {
			t.Errorf("%s: Content-Type = %q", tt.path, ct)
		}
		if resp.Header.Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: Cache-Control = %q", tt.path, resp.Header.Get("Cache-Control"))
		}
	}
}

func TestForbiddenPaths(t *testing.T) {
	paths := []string{
		"/config.json",
		"/settings.json",
		"/../config.json",
		"/%2e%2e/config.json",
		"/..%2fconfig.json",
		"/..%5cconfig.json",
		"/web/../config.json",
		"/sub/../../config.json",
		"/.secret",
		"/sub/",
		"/sub",
		"/nincs.html",
		"/CONFIG.JSON",
	}
	for _, webInBase := range []bool{false, true} {
		e := newEnv(t, webInBase)
		for _, p := range paths {
			status, body := e.rawGet(t, p)
			if status == http.StatusOK {
				t.Errorf("webInBase=%v %s: 200, tiltani kellene", webInBase, p)
			}
			if strings.Contains(body, testKey) || strings.Contains(body, "titok") {
				t.Errorf("webInBase=%v %s: a válasz titkos tartalmat ad ki: %q", webInBase, p, body)
			}
		}
	}
}

func TestMethodNotAllowed(t *testing.T) {
	e := newEnv(t, false)
	for _, c := range []struct{ method, path string }{
		{"POST", "/api/board"},
		{"DELETE", "/api/settings"},
		{"POST", "/api/settings"},
		{"PUT", "/"},
		{"POST", "/style.css"},
	} {
		resp, _ := e.do(t, c.method, c.path, "application/json", "{}")
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Errorf("%s %s: %d, várt 405", c.method, c.path, resp.StatusCode)
		}
	}
}

func TestHead(t *testing.T) {
	e := newEnv(t, false)
	resp, _ := e.do(t, "HEAD", "/", "", "")
	if resp.StatusCode != 200 {
		t.Errorf("HEAD /: %d", resp.StatusCode)
	}
}

func TestUnknownAPI(t *testing.T) {
	e := newEnv(t, false)
	resp, body := e.do(t, "GET", "/api/nincs", "", "")
	if resp.StatusCode != 404 || !strings.Contains(body, `"error"`) {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
}

func TestBoard(t *testing.T) {
	e := newEnv(t, false)
	e.board.view.Stops = []board.StopView{{ID: "BKK_A", Name: "Deák", Departures: []board.DepartureView{
		{Route: "47", Headsign: "Városház tér", Time: 1764619380},
	}}}
	resp, body := e.do(t, "GET", "/api/board", "", "")
	if resp.StatusCode != 200 || !strings.HasPrefix(resp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("%d %s", resp.StatusCode, resp.Header.Get("Content-Type"))
	}
	if resp.Header.Get("Cache-Control") != "no-store" {
		t.Errorf("Cache-Control = %q", resp.Header.Get("Cache-Control"))
	}
	var got board.View
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("érvénytelen JSON: %v", err)
	}
	if !reflect.DeepEqual(got, e.board.view) {
		t.Errorf("got %+v", got)
	}
	if strings.Contains(body, testKey) {
		t.Error("a válasz tartalmazza a kulcsot")
	}
}

func TestGetSettings(t *testing.T) {
	e := newEnv(t, false)
	_, body := e.do(t, "GET", "/api/settings", "", "")
	var got settings.Settings
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Title != "Otthon" || got.RefreshSeconds != 30 || got.Stops == nil {
		t.Errorf("got %+v", got)
	}
}

func TestPutSettings(t *testing.T) {
	e := newEnv(t, false)
	in := `{"title":" Konyha ","refreshSeconds":20,"minutesAfter":45,"maxDepartures":5,
		"stops":[{"id":"BKK_F00950","name":"Deák Ferenc tér M","label":""}]}`
	resp, body := e.do(t, "PUT", "/api/settings", "application/json; charset=utf-8", in)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	var got settings.Settings
	json.Unmarshal([]byte(body), &got)
	if got.Title != "Konyha" || len(got.Stops) != 1 {
		t.Errorf("válasz: %+v", got)
	}
	if e.board.invalidated != 1 {
		t.Errorf("Invalidate hívások: %d, várt 1", e.board.invalidated)
	}
	reopened, err := settings.Open(e.settingsPath)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(reopened.Get(), got) {
		t.Errorf("fájlban: %+v", reopened.Get())
	}
}

func TestPutSettingsInvalid(t *testing.T) {
	e := newEnv(t, false)
	before, _ := os.ReadFile(e.settingsPath)
	cases := []struct {
		name, ctype, body string
		status            int
		wantInErr         string
	}{
		{"érvénytelen érték", "application/json", `{"refreshSeconds":1,"maxDepartures":0}`, 400, "frissítési idő"},
		{"ismeretlen mező", "application/json", `{"titel":"x"}`, 400, "titel"},
		{"hibás JSON", "application/json", `{`, 400, "hibás JSON"},
		{"nem UTF-8", "application/json", "{\"title\":\"De\xe1k\"}", 400, "UTF-8"},
		{"nem JSON típus", "text/plain", `{}`, 415, "JSON"},
		{"űrlap (CSRF)", "application/x-www-form-urlencoded", `title=x`, 415, "JSON"},
		{"túl nagy", "application/json", `{"title":"` + strings.Repeat("x", 70<<10) + `"}`, 413, "túl nagy"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			resp, body := e.do(t, "PUT", "/api/settings", c.ctype, c.body)
			if resp.StatusCode != c.status {
				t.Errorf("%d, várt %d: %s", resp.StatusCode, c.status, body)
			}
			var msg struct{ Error string }
			if err := json.Unmarshal([]byte(body), &msg); err != nil || !strings.Contains(msg.Error, c.wantInErr) {
				t.Errorf("hibaüzenet %q nélkül: %s", c.wantInErr, body)
			}
		})
	}
	after, _ := os.ReadFile(e.settingsPath)
	if string(before) != string(after) || e.board.invalidated != 0 {
		t.Error("hibás kérés módosította a beállításokat")
	}
}

func TestSearch(t *testing.T) {
	e := newEnv(t, false)
	e.search.stops = []futar.Stop{
		{ID: "BKK_CS011732", Name: "Deák Ferenc tér", Routes: []string{"M1", "47"}},
		{ID: "BKK_F00950", Name: "Deák Ferenc tér M"},
	}
	resp, body := e.do(t, "GET", "/api/stops/search?q=+De%C3%A1k+", "", "")
	if resp.StatusCode != 200 {
		t.Fatalf("%d %s", resp.StatusCode, body)
	}
	if e.search.query != "Deák" {
		t.Errorf("keresett szöveg: %q", e.search.query)
	}
	var got []StopResult
	json.Unmarshal([]byte(body), &got)
	want := []StopResult{
		{ID: "BKK_CS011732", Name: "Deák Ferenc tér", Routes: []string{"M1", "47"}, Group: true},
		{ID: "BKK_F00950", Name: "Deák Ferenc tér M", Routes: []string{}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v", got)
	}
}

func TestSearchShortQuery(t *testing.T) {
	e := newEnv(t, false)
	for _, q := range []string{"", "D", "%20%20"} {
		e.search.query = "nem hívták"
		resp, body := e.do(t, "GET", "/api/stops/search?q="+q, "", "")
		if resp.StatusCode != 200 || strings.TrimSpace(body) != "[]" || e.search.query != "nem hívták" {
			t.Errorf("q=%q: %d %s (hívás: %q)", q, resp.StatusCode, body, e.search.query)
		}
	}
	resp, _ := e.do(t, "GET", "/api/stops/search?q="+strings.Repeat("a", 101), "", "")
	if resp.StatusCode != 400 {
		t.Errorf("túl hosszú keresés: %d", resp.StatusCode)
	}
}

func TestSearchError(t *testing.T) {
	e := newEnv(t, false)
	e.search.err = errors.New("BKK kérés sikertelen: key=***")
	resp, body := e.do(t, "GET", "/api/stops/search?q=Deák", "", "")
	if resp.StatusCode != http.StatusBadGateway || !strings.Contains(body, "keresés nem sikerült") {
		t.Errorf("%d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "key=") {
		t.Error("a belső hiba nem kerülhet a válaszba")
	}
	if len(e.logs) != 1 {
		t.Errorf("a hibát naplózni kell: %v", e.logs)
	}
}

func TestInfo(t *testing.T) {
	e := newEnv(t, false)
	_, body := e.do(t, "GET", "/api/info", "", "")
	if strings.TrimSpace(body) != `{"lanUrls":[]}` {
		t.Errorf("címek nélkül: %s", body)
	}

	h := New(Options{WebDir: t.TempDir(), LANURLs: []string{"http://192.168.1.10:8080"}})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/info", nil))
	var got Info
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || !reflect.DeepEqual(got.LANURLs, []string{"http://192.168.1.10:8080"}) {
		t.Errorf("címekkel: %s (%v)", rec.Body.String(), err)
	}
}

func TestSecurityHeaders(t *testing.T) {
	e := newEnv(t, false)
	resp, _ := e.do(t, "GET", "/", "", "")
	if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
		t.Error("hiányzik az X-Content-Type-Options")
	}
}
