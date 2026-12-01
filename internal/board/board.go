// Package board a kijelző adatait állítja elő: megállónként lekérdezi a BKK-t,
// gyorsítótárazza a választ, és megjeleníthető modellt készít.
package board

import (
	"context"
	"sync"
	"time"

	"myfutar/internal/futar"
	"myfutar/internal/settings"
)

// Fetcher egy megálló indulásait kéri le (a *futar.Client megfelel neki).
type Fetcher interface {
	Departures(ctx context.Context, stopID string, minutesAfter int) ([]futar.Departure, error)
}

// Alapértékek.
const (
	DefaultStaleLimit   = 5 * time.Minute
	DefaultConcurrency  = 4
	DefaultFetchTimeout = 15 * time.Second
)

// Hibaüzenetek a felületnek.
const (
	ErrMsgStale  = "Nem sikerült frissíteni, a legutóbbi adatok látszanak."
	ErrMsgFailed = "Nem sikerült lekérdezni az indulásokat."
)

// View a /api/board válasza.
type View struct {
	Title          string     `json:"title"`
	GeneratedAt    int64      `json:"generatedAt"`
	RefreshSeconds int        `json:"refreshSeconds"`
	MaxDepartures  int        `json:"maxDepartures"`
	Stops          []StopView `json:"stops"`
}

// StopView egy megálló kártyája.
type StopView struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Error      string          `json:"error"`
	UpdatedAt  int64           `json:"updatedAt"` // utolsó sikeres lekérdezés (Unix mp), 0 ha még nem volt
	Departures []DepartureView `json:"departures"`
}

// DepartureView egy indulás.
type DepartureView struct {
	Route     string `json:"route"`
	RouteType string `json:"routeType"`
	Color     string `json:"color"`
	TextColor string `json:"textColor"`
	Headsign  string `json:"headsign"`
	Time      int64  `json:"time"`
	Realtime  bool   `json:"realtime"`
}

type entry struct {
	deps []futar.Departure
	okAt time.Time // utolsó sikeres lekérdezés
	err  error     // utolsó lekérdezés hibája (nil, ha sikeres volt)
}

// Board párhuzamos használatra biztonságos. Egyszerre legfeljebb egy frissítés fut;
// a közben érkező kérések megvárják, és ugyanazt az eredményt kapják.
type Board struct {
	fetcher  Fetcher
	settings func() settings.Settings

	// Beállítható mezők (New után, első használat előtt).
	Now          func() time.Time
	StaleLimit   time.Duration
	Concurrency  int
	FetchTimeout time.Duration
	Logf         func(format string, args ...any) // nil esetén nincs naplózás

	mu          sync.Mutex
	cache       map[string]*entry
	lastRefresh time.Time
}

// New új Board-ot ad. A settingsFn minden kérésnél a friss beállításokat adja
// (pl. (*settings.Store).Get).
func New(f Fetcher, settingsFn func() settings.Settings) *Board {
	return &Board{
		fetcher:      f,
		settings:     settingsFn,
		Now:          time.Now,
		StaleLimit:   DefaultStaleLimit,
		Concurrency:  DefaultConcurrency,
		FetchTimeout: DefaultFetchTimeout,
		cache:        map[string]*entry{},
	}
}

// Invalidate üríti a gyorsítótárat; a következő Get újra lekérdez. Beállítások
// mentése után kell hívni.
func (b *Board) Invalidate() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cache = map[string]*entry{}
	b.lastRefresh = time.Time{}
}

// Get a kijelző aktuális adatait adja. Csak akkor kérdez a BKK-tól, ha az utolsó
// frissítés régebbi a beállított frissítési időnél.
func (b *Board) Get() View {
	s := b.settings()

	b.mu.Lock()
	defer b.mu.Unlock()

	now := b.Now()
	interval := time.Duration(s.RefreshSeconds) * time.Second
	if b.lastRefresh.IsZero() || now.Sub(b.lastRefresh) >= interval {
		b.refresh(s)
		now = b.Now()
		b.lastRefresh = now
	}
	return b.build(s, now)
}

// refresh minden megállót lekérdez, legfeljebb Concurrency párhuzamos kéréssel.
// A kérés saját időkorlátot kap, és nem függ a hívó HTTP kérésétől, hogy egy
// megszakított böngészőkérés ne rontsa el a többi várakozó eredményét.
func (b *Board) refresh(s settings.Settings) {
	ctx, cancel := context.WithTimeout(context.Background(), b.FetchTimeout)
	defer cancel()

	type result struct {
		id   string
		deps []futar.Departure
		err  error
	}
	results := make(chan result, len(s.Stops))
	sem := make(chan struct{}, max(1, b.Concurrency))
	var wg sync.WaitGroup
	for _, st := range s.Stops {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			deps, err := b.fetcher.Departures(ctx, id, s.MinutesAfter)
			results <- result{id, deps, err}
		}(st.ID)
	}
	wg.Wait()
	close(results)

	now := b.Now()
	fresh := make(map[string]*entry, len(s.Stops))
	for _, st := range s.Stops {
		if e, ok := b.cache[st.ID]; ok {
			fresh[st.ID] = e // a kikerült megállók itt esnek ki
		}
	}
	for r := range results {
		e := fresh[r.id]
		if e == nil {
			e = &entry{}
			fresh[r.id] = e
		}
		if r.err != nil {
			e.err = r.err
			if b.Logf != nil {
				b.Logf("BKK lekérdezés sikertelen (%s): %v", r.id, r.err)
			}
			continue
		}
		e.deps, e.okAt, e.err = r.deps, now, nil
	}
	b.cache = fresh
}

func (b *Board) build(s settings.Settings, now time.Time) View {
	v := View{
		Title:          s.Title,
		GeneratedAt:    now.Unix(),
		RefreshSeconds: s.RefreshSeconds,
		MaxDepartures:  s.MaxDepartures,
		Stops:          make([]StopView, 0, len(s.Stops)),
	}
	for _, st := range s.Stops {
		sv := StopView{ID: st.ID, Name: st.Name, Departures: []DepartureView{}}
		if st.Label != "" {
			sv.Name = st.Label
		}
		e := b.cache[st.ID]
		switch {
		case e == nil || e.okAt.IsZero():
			sv.Error = ErrMsgFailed
		case e.err != nil && now.Sub(e.okAt) > b.StaleLimit:
			sv.Error = ErrMsgFailed
			sv.UpdatedAt = e.okAt.Unix()
		default:
			if e.err != nil {
				sv.Error = ErrMsgStale
			}
			sv.UpdatedAt = e.okAt.Unix()
			sv.Departures = departures(e.deps, now, s.MaxDepartures)
		}
		v.Stops = append(v.Stops, sv)
	}
	return v
}

// departures a már elment járatokat kihagyja, és legfeljebb limit indulást ad.
func departures(deps []futar.Departure, now time.Time, limit int) []DepartureView {
	out := make([]DepartureView, 0, min(len(deps), limit))
	for _, d := range deps {
		if len(out) == limit {
			break
		}
		if d.Time.Before(now) {
			continue
		}
		out = append(out, DepartureView{
			Route:     d.Route,
			RouteType: d.RouteType,
			Color:     d.Color,
			TextColor: d.TextColor,
			Headsign:  d.Headsign,
			Time:      d.Time.Unix(),
			Realtime:  d.Realtime,
		})
	}
	return out
}
