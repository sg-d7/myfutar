package futar

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

const testKey = "teszt-kulcs-0123456789"

var testNow = time.Unix(1764619200, 0)

// serveFile egy testdata fájlt ad vissza a megadott HTTP státusszal.
func serveFile(t *testing.T, name string, status int) http.HandlerFunc {
	t.Helper()
	body, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		w.Write(body)
	}
}

func newTestClient(t *testing.T, h http.Handler) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(testKey)
	c.BaseURL = srv.URL
	c.now = func() time.Time { return testNow }
	return c
}

// assertNoKey ellenőrzi, hogy a hibaüzenet nem tartalmazza a kulcsot.
func assertNoKey(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("hibát vártunk, nil jött")
	}
	if strings.Contains(err.Error(), testKey) {
		t.Fatalf("a hibaüzenet tartalmazza az API-kulcsot: %v", err)
	}
}

func TestDepartures(t *testing.T) {
	var gotQuery map[string]string
	var gotPath, gotUA string
	h := serveFile(t, "departures_ok.json", http.StatusOK)
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUA = r.Header.Get("User-Agent")
		gotQuery = map[string]string{}
		for k := range r.URL.Query() {
			gotQuery[k] = r.URL.Query().Get(k)
		}
		h(w, r)
	}))

	deps, err := c.Departures(context.Background(), "BKK_F00001", 45)
	if err != nil {
		t.Fatal(err)
	}

	if gotPath != "/arrivals-and-departures-for-stop.json" {
		t.Errorf("útvonal = %q", gotPath)
	}
	if gotUA != "myfutar" {
		t.Errorf("User-Agent = %q", gotUA)
	}
	wantQuery := map[string]string{
		"key": testKey, "version": "3", "stopId": "BKK_F00001",
		"minutesBefore": "0", "minutesAfter": "45", "includeReferences": "true",
	}
	if !reflect.DeepEqual(gotQuery, wantQuery) {
		t.Errorf("paraméterek = %v, várt %v", gotQuery, wantQuery)
	}

	want := []Departure{
		// Csak menetrendi idő; üres stopHeadsign helyett a trip úti célja.
		{Route: "4", RouteType: "TRAM", Color: "FFD800", TextColor: "000000",
			Headsign: "Széll Kálmán tér", Time: time.Unix(1764619380, 0), Realtime: false},
		// Hiányzó trip-referencia: nincs pánik, viszonylat nélkül jelenik meg.
		{Headsign: "Ismeretlen", Time: time.Unix(1764619500, 0), Realtime: false},
		// Az előrejelzett idő előnyben a menetrendivel szemben.
		{Route: "7", RouteType: "BUS", Color: "1E1E1E", TextColor: "FFFFFF",
			Headsign: "Újpalota", Time: time.Unix(1764619860, 0), Realtime: true},
	}
	// A már elment és a csak érkező (végállomás) járat kimarad; idő szerint rendezve.
	if !reflect.DeepEqual(deps, want) {
		t.Errorf("indulások:\n got %+v\nwant %+v", deps, want)
	}
}

func TestDeparturesEmptyStopID(t *testing.T) {
	c := New(testKey)
	if _, err := c.Departures(context.Background(), "", 60); err == nil {
		t.Fatal("üres megállóazonosítóra hibát vártunk")
	}
}

func TestSearchStops(t *testing.T) {
	var gotPath, gotQuery string
	h := serveFile(t, "search_ok.json", http.StatusOK)
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotQuery = r.URL.Path, r.URL.Query().Get("query")
		h(w, r)
	}))

	stops, err := c.SearchStops(context.Background(), "  Példa  ")
	if err != nil {
		t.Fatal(err)
	}
	if gotPath != "/search.json" || gotQuery != "Példa" {
		t.Errorf("kérés = %q, query = %q", gotPath, gotQuery)
	}
	want := []Stop{
		{ID: "BKK_F00002", Name: "Példa tér", Routes: []string{"7"}},
		{ID: "BKK_F00001", Name: "Példa tér", Routes: []string{"7", "4"}},
	}
	if !reflect.DeepEqual(stops, want) {
		t.Errorf("találatok:\n got %+v\nwant %+v", stops, want)
	}
}

func TestSearchStopsEmptyQuery(t *testing.T) {
	called := false
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { called = true }))
	stops, err := c.SearchStops(context.Background(), "   ")
	if err != nil || stops != nil || called {
		t.Fatalf("üres keresés: stops=%v err=%v hívás=%v", stops, err, called)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name    string
		handler http.HandlerFunc
		check   func(t *testing.T, err error)
	}{
		{
			name:    "API hiba HTTP 200 mellett",
			handler: serveFile(t, "error_badkey.json", http.StatusOK),
			check: func(t *testing.T, err error) {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.Code != 401 || apiErr.Text != "Invalid API key" {
					t.Errorf("APIError 401-et vártunk, jött: %v", err)
				}
			},
		},
		{
			name:    "API hiba HTTP 401-gyel",
			handler: serveFile(t, "error_badkey.json", http.StatusUnauthorized),
			check: func(t *testing.T, err error) {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 401 || apiErr.Status != "UNAUTHORIZED" {
					t.Errorf("APIError HTTP 401-et vártunk, jött: %v", err)
				}
			},
		},
		{
			name: "HTTP 500 nem JSON törzzsel",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Error(w, "belső hiba", http.StatusInternalServerError)
			},
			check: func(t *testing.T, err error) {
				var apiErr *APIError
				if !errors.As(err, &apiErr) || apiErr.HTTPStatus != 500 {
					t.Errorf("APIError HTTP 500-at vártunk, jött: %v", err)
				}
			},
		},
		{
			name: "hibás JSON",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"code":200,"status":"OK","data":{`))
			},
		},
		{
			name: "rossz típusú adat",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"code":200,"status":"OK","data":{"entry":{"stopTimes":"nem lista"}}}`))
			},
		},
		{
			name: "hiányzó data",
			handler: func(w http.ResponseWriter, r *http.Request) {
				w.Write([]byte(`{"code":200,"status":"OK"}`))
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newTestClient(t, tt.handler)
			_, err := c.Departures(context.Background(), "BKK_F00001", 60)
			assertNoKey(t, err)
			if tt.check != nil {
				tt.check(t, err)
			}
		})
	}
}

func TestTimeout(t *testing.T) {
	release := make(chan struct{})
	c := newTestClient(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer close(release)
	c.HTTP.Timeout = 50 * time.Millisecond

	start := time.Now()
	_, err := c.Departures(context.Background(), "BKK_F00001", 60)
	if elapsed := time.Since(start); elapsed > 2*time.Second {
		t.Errorf("az időtúllépés túl sokáig tartott: %v", elapsed)
	}
	// A *url.Error a teljes URL-t tartalmazná a kulccsal együtt.
	assertNoKey(t, err)
}

func TestContextCanceled(t *testing.T) {
	c := newTestClient(t, serveFile(t, "departures_ok.json", http.StatusOK))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := c.Departures(ctx, "BKK_F00001", 60)
	assertNoKey(t, err)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("context.Canceled-et vártunk, jött: %v", err)
	}
}

func TestConnectionRefused(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	srv.Close()
	c := New(testKey)
	c.BaseURL = srv.URL
	_, err := c.Departures(context.Background(), "BKK_F00001", 60)
	assertNoKey(t, err)
}
