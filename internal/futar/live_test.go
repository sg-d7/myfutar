//go:build live

// Éles teszt a BKK szerverével. Csak kézzel fut:
//
//	go test -tags live -run TestLive -v ./internal/futar
//
// A kulcsot a repó gyökerében lévő config.json apiKey mezőjéből olvassa.
// Opcionális környezeti változók:
//
//	MYFUTAR_QUERY  keresett megállónév (alap: "Deák Ferenc tér")
//	MYFUTAR_STOP   lekérdezett megállóazonosító (alap: az első keresési találat)
//	MYFUTAR_SAVE=1 a nyers válaszokat kulcs nélkül a testdata/live_*.json fájlokba menti
package futar

import (
	"context"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func liveClient(t *testing.T) *Client {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "config.json"))
	if err != nil {
		t.Fatalf("config.json nem olvasható: %v", err)
	}
	var cfg struct {
		APIKey string `json:"apiKey"`
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatalf("config.json hibás: %v", err)
	}
	if cfg.APIKey == "" {
		t.Fatal("a config.json apiKey mezője üres")
	}
	return New(cfg.APIKey)
}

func envOr(name, def string) string {
	if v := strings.TrimSpace(os.Getenv(name)); v != "" {
		return v
	}
	return def
}

// saveRaw kulcs nélkül elmenti a nyers választ, ha MYFUTAR_SAVE=1.
func saveRaw(t *testing.T, c *Client, ctx context.Context, endpoint string, params url.Values, file string) {
	t.Helper()
	if os.Getenv("MYFUTAR_SAVE") != "1" {
		return
	}
	body, err := c.fetch(ctx, endpoint, params)
	if err != nil {
		t.Fatalf("mentés: %v", err)
	}
	body = []byte(c.hideKey(string(body)))
	path := filepath.Join("testdata", file)
	if err := os.WriteFile(path, body, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("elmentve: %s", path)
}

func TestLive(t *testing.T) {
	c := liveClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	query := envOr("MYFUTAR_QUERY", "Deák Ferenc tér")
	stops, err := c.SearchStops(ctx, query)
	if err != nil {
		t.Fatalf("keresés: %v", err)
	}
	t.Logf("%d találat erre: %q", len(stops), query)
	for i, s := range stops {
		if i == 10 {
			t.Log("  ...")
			break
		}
		t.Logf("  %s  %s  %v", s.ID, s.Name, s.Routes)
	}
	saveRaw(t, c, ctx, "search.json", url.Values{"query": {query}, "includeReferences": {"true"}}, "live_search.json")

	stopID := os.Getenv("MYFUTAR_STOP")
	if stopID == "" {
		if len(stops) == 0 {
			t.Fatal("nincs találat, adj meg MYFUTAR_STOP-ot")
		}
		stopID = stops[0].ID
	}

	deps, err := c.Departures(ctx, stopID, 60)
	if err != nil {
		t.Fatalf("indulások: %v", err)
	}
	t.Logf("%d indulás innen: %s", len(deps), stopID)
	for _, d := range deps {
		rt := " "
		if d.Realtime {
			rt = "*"
		}
		t.Logf("  %s%s  %-5s %-5s #%s/#%s  %s",
			d.Time.Format("15:04"), rt, d.Route, d.RouteType, d.Color, d.TextColor, d.Headsign)
	}
	saveRaw(t, c, ctx, "arrivals-and-departures-for-stop.json", url.Values{
		"stopId": {stopID}, "minutesBefore": {"0"}, "minutesAfter": {"60"}, "includeReferences": {"true"},
	}, "live_departures.json")
}
