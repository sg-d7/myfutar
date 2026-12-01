# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Projekt

BKK FUTÁR megállókijelző Go-ban. A részletes terv a PLAN.md-ben van, kövesd azt. A munka lépésenként halad (1–7. lépés); az 1. lépés az API kliens.

- Csak a Go standard könyvtárát használd.
- Windows exe a cél: GOOS=windows GOARCH=amd64.
- Az API-kulcs a config.json-ban van (`apiKey`); soha ne írd ki és ne commitold.
- Magyarul kommunikálj velem.

## Architektúra

- **Go szerver + statikus felület.** A Go program webszervert indít (`listenAddr`, alapból `:8080`). A HTML/JS/CSS fájlok a `webDir` mappából (`web/`) lemezről kerülnek kiszolgálásra, nincsenek belefordítva az exe-be (nem `embed`). A HTML oldalak statikusak; az adatot a JavaScript kéri le a Go szervertől JSON-ban. Felületmódosítás után elég a böngészőt frissíteni.
- **Útvonalak az exe mappájához képest.** A program a `config.json`-t, a `settingsFile`-t (`settings.json`) és a `web` mappát az exe saját mappájában keresi, nem a munkakönyvtárban, hogy dupla kattintással és az Indítópultból is működjön.
- **Két konfigurációs fájl.** `config.json`: indítási beállítások és API-kulcs (`apiKey`, `listenAddr`, `webDir`, `settingsFile`, `language`), kézzel szerkesztett. `settings.json`: a felület beállító oldaláról (`/settings`) mentett adatok.
- **A `config.json` soha nem lehet letölthető** a webszerveren keresztül; erre automata teszt van.
- **Otthoni hálózat, jelszó nélkül.** A szerver a LAN más eszközeiről is elérhető (pl. `http://<gép-IP>:8080/settings` telefonról). Routeren nem nyitunk portot.
- **Felület.** Keretrendszer nélkül, egy közös stíluslappal. A monitor nézet sötét, nagy betűs: megállókártyák rácsban, felül óra, a kurzor tétlenség után eltűnik; kioszk módban fut (`chrome.exe --kiosk http://localhost:8080`). A viszonylatszámok a BKK saját színeit kapják. A beállító oldal telefonon is használható legyen.

## Parancsok

```
gofmt -l .                                  # üres kimenet = rendben
go build ./...
go vet ./...
go test ./...
go test -run TestNev ./internal/futar      # egyetlen teszt futtatása
go test -tags live -run TestLive -v ./internal/futar   # éles BKK teszt, csak kézzel (config.json kulccsal)
go run . -dir .                             # fejlesztés: config/web a repó gyökeréből
GOOS=windows GOARCH=amd64 go build -o myfutar.exe .   # a 4. lépéstől
```

PowerShellben az exe fordítása: `$env:GOOS='windows'; $env:GOARCH='amd64'; go build -o myfutar.exe .`

Csomagok: `internal/futar` (BKK kliens) → `internal/board` (gyorsítótár) → `internal/server` (HTTP); `internal/config` és `internal/settings` a fájlokat kezeli; `main.go` csak összeköt.

## Tesztelési szabályok

- Minden lépés végén le kell futnia a `gofmt`, `go build`, `go vet` és `go test` parancsoknak; a 4. lépéstől az exe-t is le kell fordítani. A következő lépés csak akkor kezdődhet, ha mind sikeres.
- Ha egy teszt elbukik, a kódot kell javítani, nem a tesztet gyengíteni.
- Az automata tesztek elmentett BKK válaszokkal dolgoznak: nem hívják az éles API-t, és nem kell hozzájuk API-kulcs. Az éles API ellenőrzése külön, kézzel indítható teszt, ne fusson a `go test ./...` részeként. A BKK szervere ebből a környezetből valószínűleg nem érhető el, az éles tesztet a felhasználó futtatja a saját gépén.
- Az 1–4. lépés (Go kód) automata teszteket kap (pl. hibakezelés, `settings.json` oda-vissza mentése, `config.json` letilthatósága); az 5–7. lépéshez (felület, Windows telepítés) kézi ellenőrzőlista tartozik a PLAN.md-ben.
