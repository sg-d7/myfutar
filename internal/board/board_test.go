package board

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"myfutar/internal/futar"
	"myfutar/internal/settings"
)

var t0 = time.Unix(1764619200, 0)

// fakeClock kézzel léptethető óra.
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time          { c.mu.Lock(); defer c.mu.Unlock(); return c.t }
func (c *fakeClock) Advance(d time.Duration) { c.mu.Lock(); c.t = c.t.Add(d); c.mu.Unlock() }

// fakeFetcher megállónként beállítható választ ad, és számolja a hívásokat.
type fakeFetcher struct {
	mu        sync.Mutex
	deps      map[string][]futar.Departure
	errs      map[string]error
	calls     map[string]int
	minutes   []int
	delay     time.Duration
	active    atomic.Int32
	maxActive atomic.Int32
}

func newFetcher() *fakeFetcher {
	return &fakeFetcher{deps: map[string][]futar.Departure{}, errs: map[string]error{}, calls: map[string]int{}}
}

func (f *fakeFetcher) Departures(ctx context.Context, id string, minutesAfter int) ([]futar.Departure, error) {
	n := f.active.Add(1)
	defer f.active.Add(-1)
	for {
		m := f.maxActive.Load()
		if n <= m || f.maxActive.CompareAndSwap(m, n) {
			break
		}
	}
	if f.delay > 0 {
		time.Sleep(f.delay)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls[id]++
	f.minutes = append(f.minutes, minutesAfter)
	if err := f.errs[id]; err != nil {
		return nil, err
	}
	return f.deps[id], nil
}

func (f *fakeFetcher) set(id string, deps []futar.Departure, err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deps[id], f.errs[id] = deps, err
}

func (f *fakeFetcher) totalCalls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		n += c
	}
	return n
}

func dep(route string, at time.Duration) futar.Departure {
	return futar.Departure{Route: route, RouteType: "BUS", Color: "009EE3", TextColor: "FFFFFF",
		Headsign: "Cél " + route, Time: t0.Add(at), Realtime: true}
}

func testSettings(ids ...string) settings.Settings {
	s := settings.Default()
	s.Title = "Otthon"
	for _, id := range ids {
		s.Stops = append(s.Stops, settings.Stop{ID: id, Name: "Megálló " + id})
	}
	return s
}

type fixture struct {
	board   *Board
	fetcher *fakeFetcher
	clock   *fakeClock
	mu      sync.Mutex
	s       settings.Settings
}

func newFixture(s settings.Settings) *fixture {
	fx := &fixture{fetcher: newFetcher(), clock: &fakeClock{t: t0}, s: s}
	fx.board = New(fx.fetcher, fx.getSettings)
	fx.board.Now = fx.clock.Now
	return fx
}

func (fx *fixture) getSettings() settings.Settings {
	fx.mu.Lock()
	defer fx.mu.Unlock()
	return fx.s.Clone()
}

func (fx *fixture) setSettings(s settings.Settings) {
	fx.mu.Lock()
	fx.s = s
	fx.mu.Unlock()
}

func TestView(t *testing.T) {
	s := testSettings("BKK_A", "BKK_B")
	s.Stops[1].Label = "Saját felirat"
	fx := newFixture(s)
	fx.fetcher.set("BKK_A", []futar.Departure{dep("7", 2*time.Minute)}, nil)

	v := fx.board.Get()

	want := View{
		Title: "Otthon", GeneratedAt: t0.Unix(), RefreshSeconds: 30, MaxDepartures: 6,
		Stops: []StopView{
			{ID: "BKK_A", Name: "Megálló BKK_A", UpdatedAt: t0.Unix(), Departures: []DepartureView{{
				Route: "7", RouteType: "BUS", Color: "009EE3", TextColor: "FFFFFF",
				Headsign: "Cél 7", Time: t0.Add(2 * time.Minute).Unix(), Realtime: true,
			}}},
			{ID: "BKK_B", Name: "Saját felirat", UpdatedAt: t0.Unix(), Departures: []DepartureView{}},
		},
	}
	if !reflect.DeepEqual(v, want) {
		t.Errorf("got  %+v\nwant %+v", v, want)
	}
	if fx.fetcher.minutes[0] != 60 {
		t.Errorf("minutesAfter = %d, várt 60", fx.fetcher.minutes[0])
	}
}

func TestNoStops(t *testing.T) {
	fx := newFixture(testSettings())
	v := fx.board.Get()
	if v.Stops == nil || len(v.Stops) != 0 {
		t.Errorf("üres, nem nil listát vártunk: %#v", v.Stops)
	}
	if fx.fetcher.totalCalls() != 0 {
		t.Error("megálló nélkül nem lehet API hívás")
	}
}

func TestCacheWithinRefreshInterval(t *testing.T) {
	fx := newFixture(testSettings("BKK_A", "BKK_B"))
	fx.board.Get()
	if n := fx.fetcher.totalCalls(); n != 2 {
		t.Fatalf("első kérés: %d hívás, várt 2", n)
	}

	fx.clock.Advance(29 * time.Second)
	fx.board.Get()
	if n := fx.fetcher.totalCalls(); n != 2 {
		t.Errorf("29 mp után: %d hívás, várt 2 (gyorsítótárból)", n)
	}

	fx.clock.Advance(1 * time.Second)
	fx.board.Get()
	if n := fx.fetcher.totalCalls(); n != 4 {
		t.Errorf("30 mp után: %d hívás, várt 4 (új lekérdezés)", n)
	}
}

func TestConcurrentGetsFetchOnce(t *testing.T) {
	fx := newFixture(testSettings("BKK_A", "BKK_B", "BKK_C"))
	fx.fetcher.delay = 50 * time.Millisecond

	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if v := fx.board.Get(); len(v.Stops) != 3 {
				t.Errorf("3 megállót vártunk, jött %d", len(v.Stops))
			}
		}()
	}
	wg.Wait()
	if n := fx.fetcher.totalCalls(); n != 3 {
		t.Errorf("10 egyidejű kérés: %d API hívás, várt 3", n)
	}
}

func TestConcurrencyLimit(t *testing.T) {
	ids := make([]string, settings.MaxStops)
	for i := range ids {
		ids[i] = fmt.Sprintf("BKK_%02d", i)
	}
	fx := newFixture(testSettings(ids...))
	fx.fetcher.delay = 20 * time.Millisecond
	fx.board.Get()
	if m := fx.fetcher.maxActive.Load(); m > DefaultConcurrency || m < 2 {
		t.Errorf("egyszerre %d lekérdezés futott, várt 2..%d", m, DefaultConcurrency)
	}
	if n := fx.fetcher.totalCalls(); n != len(ids) {
		t.Errorf("%d hívás, várt %d", n, len(ids))
	}
}

func TestErrorIsolated(t *testing.T) {
	fx := newFixture(testSettings("BKK_A", "BKK_B"))
	fx.fetcher.set("BKK_A", []futar.Departure{dep("7", time.Minute)}, nil)
	fx.fetcher.set("BKK_B", nil, errors.New("hálózati hiba"))

	v := fx.board.Get()
	if v.Stops[0].Error != "" || len(v.Stops[0].Departures) != 1 {
		t.Errorf("a hibátlan megálló érintetlen kell legyen: %+v", v.Stops[0])
	}
	if v.Stops[1].Error != ErrMsgFailed || len(v.Stops[1].Departures) != 0 || v.Stops[1].UpdatedAt != 0 {
		t.Errorf("a hibás megálló: %+v", v.Stops[1])
	}
}

func TestStaleDataKeptForFiveMinutes(t *testing.T) {
	fx := newFixture(testSettings("BKK_A"))
	fx.fetcher.set("BKK_A", []futar.Departure{dep("7", 10*time.Minute), dep("9", 20*time.Minute)}, nil)
	fx.board.Get()

	var logged []string
	fx.board.Logf = func(f string, a ...any) { logged = append(logged, fmt.Sprintf(f, a...)) }
	fx.fetcher.set("BKK_A", nil, errors.New("időtúllépés"))

	// 4 perc 30 mp: hiba, de az utolsó jó adat marad.
	fx.clock.Advance(4*time.Minute + 30*time.Second)
	v := fx.board.Get()
	st := v.Stops[0]
	if st.Error != ErrMsgStale || st.UpdatedAt != t0.Unix() || len(st.Departures) != 2 {
		t.Errorf("régi adatot vártunk figyelmeztetéssel: %+v", st)
	}
	if len(logged) != 1 {
		t.Errorf("a hibát naplózni kell: %v", logged)
	}

	// 5 perc 30 mp: már csak a hiba látszik.
	fx.clock.Advance(time.Minute)
	v = fx.board.Get()
	st = v.Stops[0]
	if st.Error != ErrMsgFailed || len(st.Departures) != 0 || st.UpdatedAt != t0.Unix() {
		t.Errorf("5 perc után csak hibát vártunk: %+v", st)
	}

	// Helyreállás.
	fx.fetcher.set("BKK_A", []futar.Departure{dep("7", 10*time.Minute)}, nil)
	fx.clock.Advance(time.Minute)
	v = fx.board.Get()
	if st := v.Stops[0]; st.Error != "" || len(st.Departures) != 1 || st.UpdatedAt != fx.clock.Now().Unix() {
		t.Errorf("helyreállás után friss adatot vártunk: %+v", st)
	}
}

func TestDepartedFilteredAndLimited(t *testing.T) {
	s := testSettings("BKK_A")
	s.MaxDepartures = 2
	fx := newFixture(s)
	fx.fetcher.set("BKK_A", []futar.Departure{
		dep("1", 10*time.Second), dep("2", 2*time.Minute), dep("3", 3*time.Minute), dep("4", 4*time.Minute),
	}, nil)

	v := fx.board.Get()
	if got := routes(v.Stops[0]); !reflect.DeepEqual(got, []string{"1", "2"}) {
		t.Errorf("levágás: %v", got)
	}

	// Gyorsítótárból kiszolgálva az elment járat kimarad.
	fx.clock.Advance(20 * time.Second)
	v = fx.board.Get()
	if got := routes(v.Stops[0]); !reflect.DeepEqual(got, []string{"2", "3"}) {
		t.Errorf("elment járat szűrése: %v", got)
	}
	if fx.fetcher.totalCalls() != 1 {
		t.Error("20 mp-en belül nem lehet új lekérdezés")
	}
}

func TestInvalidate(t *testing.T) {
	fx := newFixture(testSettings("BKK_A", "BKK_B"))
	fx.board.Get()

	s := testSettings("BKK_B", "BKK_C")
	s.MinutesAfter = 90
	fx.setSettings(s)
	fx.board.Invalidate()
	v := fx.board.Get()

	if n := fx.fetcher.totalCalls(); n != 4 {
		t.Errorf("Invalidate után azonnal új lekérdezés kell: %d hívás, várt 4", n)
	}
	if fx.fetcher.minutes[len(fx.fetcher.minutes)-1] != 90 {
		t.Errorf("az új időablakkal kell lekérdezni: %v", fx.fetcher.minutes)
	}
	if len(v.Stops) != 2 || v.Stops[0].ID != "BKK_B" || v.Stops[1].ID != "BKK_C" {
		t.Errorf("az új megállólista kell: %+v", v.Stops)
	}
	if _, ok := fx.board.cache["BKK_A"]; ok {
		t.Error("a kikerült megálló maradt a gyorsítótárban")
	}
}

func TestRemovedStopDroppedWithoutInvalidate(t *testing.T) {
	fx := newFixture(testSettings("BKK_A", "BKK_B"))
	fx.board.Get()
	fx.setSettings(testSettings("BKK_B"))
	fx.clock.Advance(time.Minute)
	v := fx.board.Get()
	if len(v.Stops) != 1 || len(fx.board.cache) != 1 {
		t.Errorf("csak BKK_B maradhat: view=%d cache=%d", len(v.Stops), len(fx.board.cache))
	}
}

func routes(sv StopView) []string {
	var out []string
	for _, d := range sv.Departures {
		out = append(out, d.Route)
	}
	return out
}
