# myfutar – BKK FUTÁR megállókijelző (terv, 4. változat)

## 1. Cél

Otthoni monitoron futó kijelző, amely a kiválasztott BKK megállók következő indulásait mutatja valós idejű adatokkal. Egy Windows gépen fut egyetlen `myfutar.exe` programként; a kijelző egy kioszk módú böngésző, a beállítások a helyi hálózat bármely eszközéről (pl. telefonról) módosíthatók.

## 2. Alapdöntések

- **Go, csak standard könyvtár.** Nincs külső függőség, a `go.mod`-ban nincs `require`. (Go 1.23.)
- **Windows exe:** `GOOS=windows GOARCH=amd64`, Linuxról is fordítható.
- **A felület lemezről jön:** a HTML/JS/CSS a `web/` mappában van az exe mellett, nincs belefordítva (`embed` nincs). Felületmódosítás után elég a böngészőt frissíteni.
- **Útvonalak az exe mappájához képest:** a `config.json`, a `settings.json` és a `web/` az exe saját mappájában van (`os.Executable()` → `filepath.Dir`), így dupla kattintással és az Indítópultból is működik. Fejlesztéskor `-dir` kapcsolóval felülírható (`go run . -dir .`).
- **Otthoni hálózat, jelszó nélkül:** a szerver minden interfészen figyel (`:8080`). Routeren nem nyitunk portot. Első indításkor a Windows tűzfalban a magánhálózatot kell engedélyezni.
- **Az API-kulcs soha nem hagyja el a szervert:** nem kerül a böngészőbe, a naplóba, hibaüzenetbe vagy HTTP válaszba.

## 3. Architektúra

```
böngésző (monitor / telefon)
   │  statikus fájlok: GET /, /settings, /style.css, ...   ← web/ mappa
   │  JSON:           GET /api/board, GET|PUT /api/settings, GET /api/stops/search
   ▼
myfutar.exe
   server   ── HTTP útvonalak, statikus kiszolgálás (csak web/-ből)
   board    ── megállónkénti lekérdezés, gyorsítótár, megjelenítési modell
   settings ── settings.json betöltés / atomikus mentés / validálás
   config   ── config.json betöltés, exe-mappa feloldás
   futar    ── BKK FUTÁR API kliens és válasz-típusok
   ▼
https://futar.bkk.hu/api/query/v1/ws/otp/api/where/...
```

A böngésző soha nem hívja közvetlenül a BKK-t: minden a Go szerveren megy át, így a kulcs rejtve marad, és több néző esetén is csak egy lekérdezés megy ki.

## 4. Mappaszerkezet

```
myfutar/
  go.mod                      module myfutar
  main.go                     kapcsolók, összekötés, indítás (vékony)
  internal/config/            config.json
  internal/settings/          settings.json
  internal/futar/             API kliens
    testdata/                 elmentett BKK válaszok (kulcs nélkül!)
  internal/board/             gyorsítótár + megjelenítési modell
  internal/server/            HTTP
  web/
    index.html  monitor.js    monitor nézet
    settings.html settings.js beállító oldal
    style.css                 közös stíluslap
  config.json                 (gitignore) kulcs + indítási beállítások
  settings.json               (gitignore) a felületről mentett beállítások
  install/                    start.bat, telepítési leírás (7. lépés)
```

## 5. Konfiguráció

### 5.1 config.json – kézzel szerkesztett, indításkor olvasott

```json
{
  "apiKey": "...",
  "listenAddr": ":8080",
  "webDir": "web",
  "settingsFile": "settings.json",
  "language": "hu"
}
```

- `apiKey` kötelező; hiányában a program érthető hibával leáll.
- `webDir`, `settingsFile`: relatív útvonal esetén az exe mappájához képest.
- `language`: egyelőre csak `hu`; a felület szövegei egy helyen vannak, hogy később bővíthető legyen.
- Hiányzó mezők alapértéket kapnak; ismeretlen mező hiba (`DisallowUnknownFields`), hogy az elírás kiderüljön.

### 5.2 settings.json – a /settings oldalról mentve

```json
{
  "title": "Otthon",
  "refreshSeconds": 30,
  "minutesAfter": 60,
  "maxDepartures": 6,
  "stops": [
    { "id": "BKK_F01234", "name": "Példa megálló", "label": "" }
  ]
}
```

- Ha nem létezik, üres megállólistával indul, és a monitor a beállító oldal címét mutatja.
- Mentés atomikusan: ideiglenes fájl ugyanabba a mappába, majd `os.Rename`.
- Validálás: `refreshSeconds` 15–300, `minutesAfter` 10–180, `maxDepartures` 1–20, legfeljebb 12 megálló, megállóazonosító `^[A-Z]+_[A-Za-z0-9]+$`, szövegek hossza korlátozva.
- Párhuzamos olvasás/írás `sync.RWMutex`-szel védve.

## 6. BKK FUTÁR API

Alapcím: `https://futar.bkk.hu/api/query/v1/ws/otp/api/where/`, minden kérésben `key=<apiKey>` és `version=3`.

| Végpont | Mire |
|---|---|
| `arrivals-and-departures-for-stop.json?stopId=…&minutesBefore=0&minutesAfter=…&includeReferences=true` | indulások egy megállóból |
| `search.json?query=…` | megálló keresése név alapján (beállító oldal) |

Feldolgozás:
- A válasz `status`/`code` mezőjét ellenőrizni kell (HTTP 200 mellett is lehet hiba, pl. rossz kulcs).
- `data.entry.stopTimes[]`: `predictedDepartureTime` ha van (valós idejű), különben `departureTime`; Unix másodperc. A már elment járatok kiszűrése.
- `tripId` → `references.trips[].routeId` → `references.routes[]`: `shortName`, `color`, `textColor` (hex, `#` nélkül), `type`.
- Úti cél: `stopHeadsign`, ha üres, a trip `tripHeadsign`-ja.
- Csak a ténylegesen használt mezők kapnak Go típust; ismeretlen mezők figyelmen kívül.

Kliens:
- `http.Client` 10 s időkorláttal, `context` támogatással, `User-Agent: myfutar`.
- **Kulcs kitakarása:** a `net/http` hibái a teljes URL-t tartalmazzák; a kliens minden hibából eltávolítja a kulcsot (`key=***`), mielőtt továbbadja.
- Az alapcím a kliensben beállítható, hogy a tesztek `httptest.Server`-re irányíthassák.

## 7. Belső HTTP API

| Útvonal | Leírás |
|---|---|
| `GET /` | `web/index.html` (monitor) |
| `GET /settings` | `web/settings.html` |
| `GET /<fájl>` | statikus fájl a `web/` mappából |
| `GET /api/board` | a monitor adatai (lásd lent) |
| `GET /api/settings` | jelenlegi beállítások |
| `PUT /api/settings` | beállítások mentése; hibás adatnál 400 és magyar hibaüzenet |
| `GET /api/stops/search?q=…` | megállókeresés: `[{id, name, direction}]` |

```json
{
  "title": "Otthon",
  "generatedAt": 1764619200,
  "refreshSeconds": 30,
  "stops": [
    {
      "id": "BKK_F01234", "name": "Példa megálló", "error": "",
      "departures": [
        { "route": "7", "color": "1E1E1E", "textColor": "FFFFFF",
          "headsign": "Újpalota", "time": 1764619380, "realtime": true }
      ]
    }
  ]
}
```

A hátralévő perceket a böngésző számolja a `time` és a saját órája alapján, így két frissítés között is pontos.

Statikus kiszolgálás: `http.FileServer(http.Dir(webDir))`, de csak a `web/` gyökér alól, pont-fájlok és könyvtárlisták tiltva. A `config.json` és a `settings.json` a `web/`-en kívül van, így nem érhető el.

## 8. Gyorsítótár és frissítés

- A `board` csomag megállónként tárolja az utolsó sikeres választ és idejét.
- `GET /api/board` csak akkor kérdez a BKK-tól, ha az adat régebbi, mint `refreshSeconds`; egyszerre csak egy frissítés fut (mutex), a többi kérés a kész eredményt kapja. Így 3 néző sem jelent 3-szoros terhelést.
- Megállónként párhuzamos lekérdezés, legfeljebb 4 egyszerre.
- Hiba esetén az utolsó jó adat marad (legfeljebb 5 percig) és a megálló `error` mezőt kap; utána az indulások helyén a hiba látszik.
- Beállítás mentésekor a gyorsítótár ürül.

## 9. Felület

Közös: keretrendszer nélkül, egy `style.css`, kevés szín, a viszonylatszámok a BKK `color`/`textColor` színeivel. Minden szöveg magyar.

**Monitor (`/`):**
- Sötét háttér, nagy betűk, felül cím és óra (másodpercenként frissül).
- Megállókártyák CSS gridben, a megállók számától függően kitöltik a képernyőt.
- Soronként: viszonylatszám-jelvény, úti cél, hátralévő perc („most”, „3 perc”, 60 perc fölött óra:perc). Valós idejű adatnál kis jelölés.
- `refreshSeconds` szerinti lekérdezés; hálózati hibánál az utolsó adat marad, és látszik, mióta nem frissült.
- Az egérkurzor 3 s tétlenség után eltűnik.

**Beállítások (`/settings`):**
- Telefonon is kényelmes (egy oszlop, nagy érintési felületek).
- Megállókeresés név alapján, találat hozzáadása, sorrend módosítása (fel/le), törlés, saját címke.
- Cím, frissítési idő, időablak, indulások száma.
- Mentés gomb; siker vagy a szerver hibaüzenete jól láthatóan.

## 10. Hibakezelés és naplózás

- Indulási hibák (hiányzó/hibás `config.json`, foglalt port, hiányzó `web/`) érthető magyar üzenettel, és ha dupla kattintással indult, a konzolablak Enterig nyitva marad.
- Napló a konzolra (`log`), kulcs nélkül; BKK hibák megállóazonosítóval.
- Leállítás Ctrl+C-re: `http.Server.Shutdown`.

## 11. Lépések

| # | Lépés | Eredmény |
|---|---|---|
| 1 | API kliens (`internal/futar`) | indulások és keresés lekérdezése, feldolgozás, kulcs kitakarása |
| 2 | Konfiguráció (`internal/config`, `internal/settings`) | betöltés, alapértékek, validálás, atomikus mentés |
| 3 | Gyorsítótár (`internal/board`) | megjelenítési modell, frissítési szabályok, hibatűrés |
| 4 | HTTP szerver + `main.go` | útvonalak, statikus kiszolgálás, futtatható exe |
| 5 | Monitor felület | `index.html`, `monitor.js`, `style.css` |
| 6 | Beállító felület | `settings.html`, `settings.js` |
| 7 | Windows telepítés | `install/start.bat`, Indítópult, tűzfal, kioszk mód |

Az 1. lépés után a felhasználó a saját gépén lefuttatja az éles tesztet a kulcsával (12.2), és az ott elmentett válaszok kerülnek a `testdata/`-ba (kulcs nélkül).

## 12. Tesztelés lépésenként

### 12.1 Általános szabály

Minden lépés végén sikeresen le kell futnia:

```
gofmt -l .        # üres kimenet
go build ./...
go vet ./...
go test ./...
```

A 4. lépéstől ezen felül: `GOOS=windows GOARCH=amd64 go build -o myfutar.exe .`
A következő lépés csak akkor kezdődhet, ha mind sikeres. Ha egy teszt elbukik, a kódot kell javítani, nem a tesztet gyengíteni.

### 12.2 Teszt API-kulcs nélkül, éles teszt külön

- Az automata tesztek a `testdata/` elmentett BKK válaszait egy `httptest.Server`-ről kapják; nem hívják az éles API-t, kulcs nem kell.
- Az éles teszt `//go:build live` címkével külön fájlban van, a `config.json`-ból olvassa a kulcsot, és csak kézzel fut:
  `go test -tags live -run TestLive -v ./internal/futar`

### 12.3 Tesztesetek

**1. API kliens**
- Mintaválaszból helyes indulások: viszonylat, szín, úti cél, idő; valós idejű idő előnyben.
- Hiányzó `stopHeadsign` → `tripHeadsign`; hiányzó route-referencia nem okoz pánikot.
- Elment járatok kiszűrve, idő szerint rendezve.
- API-szintű hiba (`status` ≠ OK, pl. rossz kulcs) és HTTP 500 → hiba.
- Hibás JSON → hiba, nem pánik.
- Időtúllépés → hiba a beállított időn belül.
- Egyik hibaüzenet sem tartalmazza a kulcsot.
- Keresés: mintaválaszból megállólista.

**2. Konfiguráció**
- Hiányzó mezők alapértéket kapnak; hiányzó `apiKey` és ismeretlen mező → hiba.
- Relatív útvonalak az exe/`-dir` mappához képest oldódnak fel.
- `settings.json` mentés → betöltés oda-vissza azonos.
- Hiányzó `settings.json` → üres, érvényes beállítás.
- Érvénytelen értékek (határok, rossz azonosító, túl sok megálló) → hiba.
- Mentés után nem marad ideiglenes fájl.

**3. Gyorsítótár**
- `refreshSeconds`-on belüli második kérés nem hív API-t (számláló hamis kliensen).
- Egyidejű kérések egyetlen lekérdezést indítanak.
- Egy megálló hibája nem rontja el a többit; az utolsó jó adat megmarad, 5 perc után hiba.
- `maxDepartures` szerinti levágás.
- Beállítás mentése után új lekérdezés.

**4. HTTP szerver**
- `GET /`, `/settings`, `/style.css` → 200 a `web/`-ből.
- **`/config.json`, `/settings.json`, `/../config.json`, `/%2e%2e/config.json` → nem 200, és a válaszban nincs kulcs.**
- `GET /api/board` érvényes JSON, kulcs nélkül.
- `PUT /api/settings` érvényes adattal 200 és fájlba ír; érvénytelennel 400.
- Rossz metódus → 405.
- A Windows exe lefordul.

**5–7. Kézi ellenőrzőlista**
- [ ] Monitor: 1, 4 és 9 megállóval is kitölti a képernyőt, a betűk 3 m-ről olvashatók.
- [ ] Az óra jár, a percek két frissítés között is csökkennek.
- [ ] Hálózat kihúzásakor az utolsó adat marad, és látszik a hiba.
- [ ] A kurzor 3 s után eltűnik, mozgatásra visszajön.
- [ ] Beállítások telefonról: keresés, hozzáadás, sorrend, törlés, mentés; a monitor a következő frissítéskor átvált.
- [ ] Érvénytelen beállításnál érthető hibaüzenet.
- [ ] `myfutar.exe` dupla kattintással indul; hibás `config.json`-nál olvasható hiba és nyitva marad az ablak.
- [ ] Tűzfal: a magánhálózat engedélyezése után a telefon eléri a `/settings`-et.
- [ ] Indítópultból újraindítás után a szerver és a kioszk böngésző magától elindul.

### 12.4 Sor a CLAUDE.md-be

> Minden lépés végén futtasd: `gofmt -l .`, `go build ./...`, `go vet ./...`, `go test ./...` (a 4. lépéstől a Windows exe fordítását is); csak ha mind sikeres, kezdd a következő lépést, és elbukó tesztnél a kódot javítsd, ne a tesztet gyengítsd.
