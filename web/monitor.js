// myfutar – monitor nézet.
// Az adatot a /api/board-ról kéri le refreshSeconds másodpercenként; a hátralévő
// perceket másodpercenként újraszámolja a saját órája alapján.
"use strict";

(function () {
  const RETRY_SECONDS = 10; // sikertelen lekérés után ennyi mp múlva próbálja újra
  const FETCH_TIMEOUT_MS = 25000; // a szerver BKK időkorlátja 15 mp
  const CURSOR_IDLE_MS = 3000;

  const $ = (id) => document.getElementById(id);
  const els = {
    title: $("title"),
    status: $("status"),
    grid: $("grid"),
    time: $("clock-time"),
    sec: $("clock-sec"),
    date: $("clock-date"),
  };

  const fmtTime = new Intl.DateTimeFormat("hu-HU", { hour: "2-digit", minute: "2-digit" });
  const fmtDate = new Intl.DateTimeFormat("hu-HU", { month: "long", day: "numeric", weekday: "long" });

  let board = null; // utolsó sikeres válasz
  let lastOkAt = 0; // utolsó sikeres lekérés (kliensidő, ms)
  let offsetSec = 0; // szerveridő - kliensidő (mp)
  let connError = false;
  // A beállító oldal címe; a monitor gépén a localhost telefonról nem érhető el,
  // ezért ha van, a hálózati címet mutatjuk.
  let settingsUrl = location.origin + "/settings";

  fetch("/api/info", { cache: "no-store" })
    .then((r) => (r.ok ? r.json() : null))
    .then((info) => {
      if (info && info.lanUrls && info.lanUrls.length > 0) {
        settingsUrl = info.lanUrls[0] + "/settings";
        render();
      }
    })
    .catch(() => {});

  // ---------- segédfüggvények ----------

  function el(tag, className, text) {
    const e = document.createElement(tag);
    if (className) e.className = className;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  const HEX = /^[0-9a-fA-F]{6}$/;

  function badge(route, routeType, color, textColor) {
    const b = el("span", "badge", route || "?");
    if (HEX.test(color || "")) b.style.background = "#" + color;
    if (HEX.test(textColor || "")) b.style.color = "#" + textColor;
    if (routeType === "SUBWAY") b.classList.add("subway");
    return b;
  }

  function nowSec() {
    return Date.now() / 1000 + offsetSec;
  }

  // Rács mérete a megállók számából: széles képernyőn inkább több oszlop.
  function gridSize(n) {
    if (n <= 1) return [1, 1];
    if (n <= 3) return [n, 1];
    if (n === 4) return [2, 2];
    if (n <= 6) return [3, 2];
    if (n <= 9) return [3, 3];
    return [4, 3];
  }

  function ago(sec) {
    const m = Math.round(sec / 60);
    return m < 1 ? "kevesebb mint egy perce" : m + " perce";
  }

  // ---------- óra ----------

  function tickClock() {
    const d = new Date();
    els.time.textContent = fmtTime.format(d);
    els.sec.textContent = String(d.getSeconds()).padStart(2, "0");
    els.date.textContent = fmtDate.format(d);
  }

  // ---------- megjelenítés ----------

  function renderWhen(cell, dep, now) {
    const diff = dep.time - now;
    const mins = Math.floor(diff / 60);
    cell.className = "when";
    cell.replaceChildren();
    if (mins < 1) {
      cell.classList.add("now");
      cell.textContent = "most";
    } else if (mins < 60) {
      cell.append(String(mins), el("span", "unit", "perc"));
    } else {
      cell.classList.add("clocktime");
      cell.textContent = fmtTime.format(new Date(dep.time * 1000));
    }
    if (dep.realtime) {
      cell.classList.add("rt");
      cell.title = "Valós idejű adat";
    } else {
      cell.title = "Menetrend szerinti idő";
    }
  }

  function renderCard(stop, maxDeps, now) {
    const card = el("section", "card");
    const head = el("header", "card-head");
    head.append(el("h2", "", stop.name));
    card.append(head);

    // A két lekérés között elment járatok kimaradnak.
    const deps = (stop.departures || []).filter((d) => d.time - now > -30).slice(0, maxDeps);

    if (stop.error && deps.length > 0 && stop.updatedAt) {
      head.append(el("span", "note", "frissítve " + ago(now - stop.updatedAt)));
    }

    if (deps.length === 0) {
      const msg = stop.error ? stop.error : "Nincs induló járat a következő időszakban.";
      card.append(el("div", stop.error ? "empty error" : "empty", msg));
      return card;
    }

    const list = el("ul", "deps");
    list.style.setProperty("--n", String(maxDeps));
    for (const d of deps) {
      const li = el("li", "dep");
      li.append(badge(d.route, d.routeType, d.color, d.textColor));
      li.append(el("span", "headsign", d.headsign || ""));
      const when = el("span", "when");
      renderWhen(when, d, now);
      li.append(when);
      list.append(li);
    }
    card.append(list);
    return card;
  }

  function renderMessage(strong, text, link) {
    const box = el("div", "message");
    box.append(el("strong", "", strong));
    if (text) box.append(el("span", "", text));
    if (link) {
      const a = el("a", "", link);
      a.href = link;
      box.append(a);
    }
    els.grid.style.setProperty("--cols", "1");
    els.grid.style.setProperty("--rows", "1");
    els.grid.replaceChildren(box);
  }

  function render() {
    const now = nowSec();
    renderStatus(now);
    if (!board) return;

    els.title.textContent = board.title || "";
    document.title = board.title ? board.title + " – myfutar" : "myfutar";

    const stops = board.stops || [];
    if (stops.length === 0) {
      renderMessage(
        "Még nincs kiválasztott megálló.",
        "A megállókat a beállító oldalon adhatod hozzá, akár telefonról is:",
        settingsUrl
      );
      return;
    }

    // Minden kártya ugyanannyi sort kap, hogy a betűméret egyforma legyen.
    const maxDeps = Math.max(1, board.maxDepartures || 6);
    const [cols, rows] = gridSize(stops.length);
    els.grid.style.setProperty("--cols", String(cols));
    els.grid.style.setProperty("--rows", String(rows));
    els.grid.replaceChildren(...stops.map((s) => renderCard(s, maxDeps, now)));
  }

  function renderStatus(now) {
    if (!connError) {
      els.status.textContent = "";
      return;
    }
    els.status.textContent = lastOkAt
      ? "Nincs kapcsolat a szerverrel – utolsó frissítés " + ago((Date.now() - lastOkAt) / 1000)
      : "Nincs kapcsolat a szerverrel, újrapróbálkozás…";
  }

  // ---------- lekérés ----------

  async function load() {
    let next = RETRY_SECONDS;
    const ctrl = new AbortController();
    const timer = setTimeout(() => ctrl.abort(), FETCH_TIMEOUT_MS);
    try {
      const res = await fetch("/api/board", { cache: "no-store", signal: ctrl.signal });
      if (!res.ok) throw new Error("HTTP " + res.status);
      const data = await res.json();
      board = data;
      lastOkAt = Date.now();
      offsetSec = data.generatedAt ? data.generatedAt - Date.now() / 1000 : 0;
      connError = false;
      next = Math.max(5, data.refreshSeconds || 30);
    } catch (e) {
      connError = true;
      if (!board) {
        renderMessage("Nincs kapcsolat a szerverrel.", "Újrapróbálkozás " + RETRY_SECONDS + " másodperc múlva…");
      }
    } finally {
      clearTimeout(timer);
    }
    render();
    setTimeout(load, next * 1000);
  }

  // ---------- egérkurzor elrejtése ----------

  let cursorTimer = 0;
  function showCursor() {
    document.body.classList.remove("hide-cursor");
    clearTimeout(cursorTimer);
    cursorTimer = setTimeout(() => document.body.classList.add("hide-cursor"), CURSOR_IDLE_MS);
  }
  for (const ev of ["mousemove", "mousedown", "touchstart", "keydown"]) {
    window.addEventListener(ev, showCursor, { passive: true });
  }

  // ---------- indítás ----------

  // Másodpercenként az óra; 5 mp-enként a percek újraszámolása a meglévő adatból (új lekérés nélkül).
  function everySecond() {
    tickClock();
    if (new Date().getSeconds() % 5 === 0) render();
  }

  tickClock();
  showCursor();
  load();
  setInterval(everySecond, 1000);
})();
