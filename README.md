# myfutar – BKK FUTÁR megállókijelző

Otthoni monitorra szánt kijelző, amely a kiválasztott BKK megállók következő indulásait mutatja valós idejű adatokkal. Egyetlen Windows programból (`myfutar.exe`) áll, amely helyi webszervert indít. A kijelzőt böngésző jeleníti meg, a beállítások pedig az otthoni hálózat bármely eszközéről, például telefonról is módosíthatók.

- **Monitor:** `http://localhost:8080`
- **Beállítások:** `http://localhost:8080/settings`, telefonról `http://<gép-IP>:8080/settings`

A részletes terv és a döntések indoklása a [PLAN.md](PLAN.md)-ben van.

## Követelmények

- **Go 1.23** vagy újabb (csak fordításhoz). Külső csomag nem kell, csak a Go standard könyvtárát használjuk.
- **BKK FUTÁR API-kulcs:** igényelhető a BKK OpenData portálon (https://opendata.bkk.hu).
- **Futtatás:** Windows 10/11 (64 bites) és egy modern böngésző (Edge vagy Chrome).

## Telepítés

A futtatáshoz három dolog kell, egy mappában:

```
myfutar\
  myfutar.exe
  config.json
  web\            (index.html, monitor.js, settings.html, settings.js, style.css)
```

A program a `config.json`-t és a `web` mappát a saját mappájában keresi, nem a munkakönyvtárban. Ezért dupla kattintással és parancsikonról is működik. A `settings.json` az első mentéskor jön létre ugyanitt.

1. Másold a fenti fájlokat egy mappába, pl. `C:\myfutar`.
2. Hozd létre a `config.json`-t (lásd lent), benne az API-kulcsoddal.
3. Indítsd el a `myfutar.exe`-t dupla kattintással. A konzolablak kiírja a címeket.
4. Első indításkor a Windows tűzfal rákérdez a hálózati hozzáférésre. Itt a **Magánhálózatok** legyen bejelölve, a nyilvános ne. Ha a telefon ezután sem éri el az oldalt, a Windows valószínűleg nyilvánosnak tartja az otthoni Wi-Fit: a hálózat tulajdonságainál állítsd „Magánhálózat”-ra.
5. Nyisd meg a `http://localhost:8080/settings` oldalt, és add hozzá a megállókat.
6. Nyisd meg a monitort kioszk módban (teljes képernyő, kilépés: `Alt+F4`):

   ```
   "C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe" --kiosk http://localhost:8080 --edge-kiosk-type=fullscreen
   ```

   Chrome esetén: `chrome.exe --kiosk http://localhost:8080`

A szerver a konzolablak bezárásával vagy `Ctrl+C`-vel áll le.

> A routeren **ne** nyiss portot: az oldalon nincs jelszó, ezért csak az otthoni hálózatról szabad elérhetőnek lennie.

> Az automatikus indulás (Indítópult, `start.bat`) még nem készült el; ez a terv 7. lépése.

## Beállítások

### config.json – kézzel szerkesztendő, indításkor olvasott

```json
{
  "apiKey": "ide-jon-a-bkk-api-kulcs",
  "listenAddr": ":8080",
  "webDir": "web",
  "settingsFile": "settings.json",
  "language": "hu"
}
```

| Mező | Kötelező | Alapérték | Leírás |
|---|---|---|---|
| `apiKey` | igen | – | BKK FUTÁR API-kulcs. Soha nem kerül a böngészőbe vagy a naplóba. |
| `listenAddr` | nem | `:8080` | A szerver címe. `:8080`: elérhető a hálózatról is. `127.0.0.1:8080`: csak erről a gépről (ilyenkor a tűzfal nem kérdez). |
| `webDir` | nem | `web` | A felület mappája; a relatív útvonal a program mappájához képest értendő. |
| `settingsFile` | nem | `settings.json` | A felületről mentett beállítások fájlja. |
| `language` | nem | `hu` | Egyelőre csak `hu`. |

Az elírt vagy ismeretlen mezőnév (pl. `listenAdr`) hiba: a program induláskor jelzi, és leáll.

A `config.json` és a `settings.json` szerepel a `.gitignore`-ban; ne kerüljenek verziókezelésbe.

### settings.json – a /settings oldalról mentve

Nem kell kézzel szerkeszteni. Ha nem létezik, a program üres megállólistával indul.

| Mező | Tartomány | Alapérték |
|---|---|---|
| `title` – a monitor címe | legfeljebb 60 karakter | üres |
| `refreshSeconds` – milyen gyakran kérdez a BKK-tól | 15–300 mp | 30 |
| `minutesAfter` – hány percre előre | 10–180 perc | 60 |
| `maxDepartures` – indulások megállónként | 1–20 | 6 |
| `stops` – megállók (`id`, `name`, `label`) | legfeljebb 12 | üres |

## Fordítás

Windowson (PowerShell vagy Git Bash), a projekt gyökeréből:

```
go build -o myfutar.exe .
```

Linuxról vagy macOS-ről Windowsra:

```
GOOS=windows GOARCH=amd64 go build -o myfutar.exe .
```

PowerShellben, ha a célgép eltér a fordító gépétől:

```
$env:GOOS='windows'; $env:GOARCH='amd64'; go build -o myfutar.exe .
```

A felület (`web` mappa) nincs belefordítva a programba: a `web` mappát az exe mellé kell másolni. Cserébe a felület módosítása után nem kell újrafordítani, és a programot sem kell újraindítani; elég a böngészőt frissíteni.

## Fejlesztés

### Futtatás forrásból

```
go run . -dir .
```

A `-dir` kapcsoló adja meg, hol van a `config.json`. Nélküle a program a lefordított exe mappájában keresné, ami `go run` esetén egy ideiglenes mappa.

### Tesztek

Minden lépés végén ezeknek kell hibátlanul lefutniuk:

```
gofmt -l .          # üres kimenet = rendben
go build ./...
go vet ./...
go test ./...
```

Egyetlen teszt futtatása:

```
go test -run TestDepartures -v ./internal/futar
```

Az automata tesztek elmentett mintaválaszokkal dolgoznak (`internal/futar/testdata`), nem hívják a BKK-t, és nem kell hozzájuk API-kulcs.

**Éles teszt** a BKK szerverével (csak kézzel fut, a `config.json` kulcsát használja):

```
go test -tags live -run TestLive -v ./internal/futar
```

Opcionális környezeti változók:

| Változó | Jelentés |
|---|---|
| `MYFUTAR_QUERY` | keresett megállónév (alap: „Deák Ferenc tér”) |
| `MYFUTAR_STOP` | lekérdezett megállóazonosító (alap: az első találat) |
| `MYFUTAR_SAVE=1` | a valódi válaszokat kulcs nélkül a `testdata/live_*.json` fájlokba menti |

### Szerkezet

```
main.go                  indítás: beállítások betöltése, összekötés, webszerver
console_windows.go       dupla kattintásos indítás felismerése (hiba esetén nyitva marad az ablak)
internal/futar/          BKK FUTÁR API kliens (indulások, megállókeresés)
internal/config/         config.json
internal/settings/       settings.json: ellenőrzés, félbeszakadás ellen védett mentés
internal/board/          gyorsítótár és a monitor adatai
internal/server/         HTTP: statikus felület és JSON API
web/                     felület (HTML, JS, CSS; keretrendszer nélkül)
```

Az adatok útja: böngésző → `server` → `board` (gyorsítótár) → `futar` → BKK. A böngésző soha nem hívja közvetlenül a BKK-t, így a kulcs a szerveren marad. Több néző esetén is csak `refreshSeconds` másodpercenként megy kérés a BKK felé.

### HTTP API

| Útvonal | Leírás |
|---|---|
| `GET /api/board` | a monitor adatai: megállók, indulások, hibák |
| `GET /api/settings` | a jelenlegi beállítások |
| `PUT /api/settings` | mentés (`Content-Type: application/json`); hibás adatnál 400 és magyar hibaüzenet |
| `GET /api/stops/search?q=…` | megállókeresés név alapján (legalább 2 karakter) |
| `GET /api/info` | a szerver hálózati címei |

A `/settings?q=Deák` cím előre kitöltött kereséssel nyitja meg a beállító oldalt.

## Hibaelhárítás

| Jelenség | Ok és megoldás |
|---|---|
| „nem található a config.json” | A `config.json` nem a `myfutar.exe` mellett van. |
| „hiányzik az apiKey” / `unknown field "…"` | Hibás a `config.json`: hiányzik a kulcs, vagy elírt mezőnév van benne. A hibaüzenet megnevezi a mezőt. |
| „foglalt a port?” | Már fut egy `myfutar.exe`, vagy más program használja a 8080-as portot. Zárd be a másikat, vagy írj más portot a `listenAddr`-be. |
| „nem található a felület mappája” | Hiányzik a `web` mappa az exe mellől. |
| A monitoron „Nem sikerült lekérdezni az indulásokat.” | A BKK nem érhető el, vagy hibás a megállóazonosító. A részletek a konzolablakban látszanak. |
| A monitor felül „Nincs kapcsolat a szerverrel” | Leállt a `myfutar.exe`. |
| Telefonról nem érhető el | Tűzfal: a magánhálózat engedélyezve van? A Wi-Fi „Magánhálózat”-ra van állítva? Egy hálózaton van a telefon és a gép? |

Üdv,
Simor Gábor