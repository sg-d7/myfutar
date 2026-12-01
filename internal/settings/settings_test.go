package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func validSettings() Settings {
	return Settings{
		Title:          "Otthon",
		RefreshSeconds: 30,
		MinutesAfter:   60,
		MaxDepartures:  6,
		Stops: []Stop{
			{ID: "BKK_F00950", Name: "Deák Ferenc tér M", Label: "Reptér felé"},
			{ID: "BKK_007884", Name: "Deák Ferenc tér M"},
		},
	}
}

func TestRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	want := validSettings()
	if _, err := st.Save(want); err != nil {
		t.Fatal(err)
	}

	st2, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := st2.Get(); !reflect.DeepEqual(got, want) {
		t.Errorf("visszaolvasva:\n got %+v\nwant %+v", got, want)
	}
}

func TestMissingFileGivesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got := st.Get()
	if !reflect.DeepEqual(got, Default()) {
		t.Errorf("got %+v, várt alapérték", got)
	}
	if err := got.Validate(); err != nil {
		t.Errorf("az alapérték legyen érvényes: %v", err)
	}
	if got.Stops == nil {
		t.Error("a megállólista ne legyen nil (JSON-ban [] legyen)")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Error("Open ne hozza létre a fájlt")
	}
}

func TestDecodeFillsDefaults(t *testing.T) {
	s, err := Decode(strings.NewReader(`{"title": "  Konyha  "}`))
	if err != nil {
		t.Fatal(err)
	}
	want := Default()
	want.Title = "Konyha"
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got %+v\nwant %+v", s, want)
	}
}

func TestNormalizeTrims(t *testing.T) {
	s := validSettings()
	s.Stops[0] = Stop{ID: " BKK_F00950 ", Name: " Deák ", Label: "  "}
	n := s.Normalized()
	if n.Stops[0] != (Stop{ID: "BKK_F00950", Name: "Deák"}) {
		t.Errorf("got %+v", n.Stops[0])
	}
	if s.Stops[0].ID != " BKK_F00950 " {
		t.Error("Normalized ne módosítsa az eredetit")
	}
}

func TestValidate(t *testing.T) {
	long := func(n int) string { return strings.Repeat("é", n) }
	tests := []struct {
		name      string
		mod       func(*Settings)
		wantInErr string // üres = érvényes
	}{
		{"érvényes", func(s *Settings) {}, ""},
		{"üres megállólista", func(s *Settings) { s.Stops = []Stop{} }, ""},
		{"határértékek alul", func(s *Settings) { s.RefreshSeconds, s.MinutesAfter, s.MaxDepartures = 15, 10, 1 }, ""},
		{"határértékek felül", func(s *Settings) { s.RefreshSeconds, s.MinutesAfter, s.MaxDepartures = 300, 180, 20 }, ""},
		{"cím pont 60 ékezetes karakter", func(s *Settings) { s.Title = long(60) }, ""},
		{"gyűjtőazonosító", func(s *Settings) { s.Stops[0].ID = "BKK_CS011732" }, ""},
		{"túl rövid frissítés", func(s *Settings) { s.RefreshSeconds = 14 }, "frissítési idő"},
		{"túl hosszú frissítés", func(s *Settings) { s.RefreshSeconds = 301 }, "frissítési idő"},
		{"túl kicsi időablak", func(s *Settings) { s.MinutesAfter = 9 }, "időablak"},
		{"túl nagy időablak", func(s *Settings) { s.MinutesAfter = 181 }, "időablak"},
		{"nulla indulás", func(s *Settings) { s.MaxDepartures = 0 }, "indulások száma"},
		{"túl sok indulás", func(s *Settings) { s.MaxDepartures = 21 }, "indulások száma"},
		{"túl hosszú cím", func(s *Settings) { s.Title = long(61) }, "cím"},
		{"túl sok megálló", func(s *Settings) {
			s.Stops = nil
			for i := 0; i <= MaxStops; i++ {
				s.Stops = append(s.Stops, Stop{ID: "BKK_F" + strings.Repeat("0", i+1), Name: "x"})
			}
		}, "legfeljebb 12 megálló"},
		{"kisbetűs előtag", func(s *Settings) { s.Stops[0].ID = "bkk_F00950" }, "érvénytelen azonosító"},
		{"hiányzó előtag", func(s *Settings) { s.Stops[0].ID = "F00950" }, "érvénytelen azonosító"},
		{"szóköz az azonosítóban", func(s *Settings) { s.Stops[0].ID = "BKK_F 0950" }, "érvénytelen azonosító"},
		{"útvonal az azonosítóban", func(s *Settings) { s.Stops[0].ID = "BKK_../x" }, "érvénytelen azonosító"},
		{"ismétlődő megálló", func(s *Settings) { s.Stops[1].ID = s.Stops[0].ID }, "már szerepel"},
		{"hiányzó név", func(s *Settings) { s.Stops[1].Name = "" }, "2. megálló: hiányzik a név"},
		{"túl hosszú név", func(s *Settings) { s.Stops[0].Name = long(101) }, "név legfeljebb"},
		{"túl hosszú felirat", func(s *Settings) { s.Stops[0].Label = long(61) }, "felirat legfeljebb"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := validSettings()
			tt.mod(&s)
			err := s.Validate()
			if tt.wantInErr == "" {
				if err != nil {
					t.Fatalf("érvényesnek kellene lennie: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tt.wantInErr) {
				t.Fatalf("%q hibát vártunk, jött: %v", tt.wantInErr, err)
			}
		})
	}
}

func TestValidateReportsAllErrors(t *testing.T) {
	s := validSettings()
	s.RefreshSeconds = 0
	s.MaxDepartures = 0
	err := s.Validate()
	if err == nil || !strings.Contains(err.Error(), "frissítési idő") || !strings.Contains(err.Error(), "indulások száma") {
		t.Fatalf("mindkét hibát vártuk: %v", err)
	}
}

func TestDecodeErrors(t *testing.T) {
	for name, in := range map[string]string{
		"ismeretlen mező": `{"titel": "x"}`,
		"hibás JSON":      `{"title": `,
		"rossz típus":     `{"refreshSeconds": "30"}`,
		"további adat":    `{} {}`,
		"érvénytelen":     `{"refreshSeconds": 1}`,
		"nem UTF-8":       "{\"title\": \"De\xe1k\"}", // Latin-2/Windows-1250 „á”
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := Decode(strings.NewReader(in)); err == nil {
				t.Fatal("hibát vártunk")
			}
		})
	}
}

func TestOpenInvalidFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte(`{"refreshSeconds": 1}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("hibás fájlra hibát vártunk")
	}
}

func TestSaveInvalidKeepsOld(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	st, _ := Open(path)
	good := validSettings()
	if _, err := st.Save(good); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)

	bad := validSettings()
	bad.RefreshSeconds = 1
	if _, err := st.Save(bad); err == nil {
		t.Fatal("érvénytelen mentésre hibát vártunk")
	}
	after, _ := os.ReadFile(path)
	if string(before) != string(after) {
		t.Error("érvénytelen mentés módosította a fájlt")
	}
	if !reflect.DeepEqual(st.Get(), good) {
		t.Error("érvénytelen mentés módosította a memóriában lévő értéket")
	}
}

func TestSaveNormalizes(t *testing.T) {
	st, _ := Open(filepath.Join(t.TempDir(), "settings.json"))
	s := validSettings()
	s.Title = "  Otthon  "
	saved, err := st.Save(s)
	if err != nil {
		t.Fatal(err)
	}
	if saved.Title != "Otthon" || st.Get().Title != "Otthon" {
		t.Errorf("a mentett cím legyen levágva: %q / %q", saved.Title, st.Get().Title)
	}
}

func TestNoTempFilesLeft(t *testing.T) {
	dir := t.TempDir()
	st, _ := Open(filepath.Join(dir, "settings.json"))
	for i := 0; i < 3; i++ {
		if _, err := st.Save(validSettings()); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 || entries[0].Name() != "settings.json" {
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		t.Errorf("csak a settings.json maradhat, ezek vannak: %v", names)
	}
}

func TestSaveFailsInMissingDir(t *testing.T) {
	st, _ := Open(filepath.Join(t.TempDir(), "nincs", "settings.json"))
	if _, err := st.Save(validSettings()); err == nil {
		t.Fatal("nem létező mappába mentésre hibát vártunk")
	}
	if !reflect.DeepEqual(st.Get(), Default()) {
		t.Error("sikertelen mentés után a régi értéknek kell maradnia")
	}
}

func TestGetReturnsCopy(t *testing.T) {
	st, _ := Open(filepath.Join(t.TempDir(), "settings.json"))
	if _, err := st.Save(validSettings()); err != nil {
		t.Fatal(err)
	}
	got := st.Get()
	got.Stops[0].Name = "módosítva"
	if st.Get().Stops[0].Name == "módosítva" {
		t.Error("a Get által visszaadott érték módosítása a tárolót is módosította")
	}
}

func TestConcurrentAccess(t *testing.T) {
	st, _ := Open(filepath.Join(t.TempDir(), "settings.json"))
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() {
			defer wg.Done()
			if _, err := st.Save(validSettings()); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := st.Get().Validate(); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
