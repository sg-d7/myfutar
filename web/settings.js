// myfutar – beállító oldal.
// A beállításokat a /api/settings-ről tölti be, és PUT kéréssel menti. Az ellenőrzést
// a szerver végzi; a hibaüzeneteit változatlanul megjelenítjük.
"use strict";

(function () {
  const MAX_STOPS = 12;
  const SEARCH_DELAY_MS = 350;

  const $ = (id) => document.getElementById(id);
  const els = {
    main: $("main"),
    loading: $("loading"),
    title: $("title"),
    refreshSeconds: $("refreshSeconds"),
    minutesAfter: $("minutesAfter"),
    maxDepartures: $("maxDepartures"),
    stopList: $("stop-list"),
    stopCount: $("stop-count"),
    noStops: $("no-stops"),
    search: $("search"),
    searchStatus: $("search-status"),
    results: $("results"),
    saveBar: $("save-bar"),
    saveMsg: $("save-msg"),
    save: $("save"),
  };

  let s = null; // szerkesztett beállítások
  let saved = ""; // utoljára mentett állapot JSON-ja (a változás érzékeléséhez)
  let lastResults = [];
  let saving = false;

  function el(tag, className, text) {
    const e = document.createElement(tag);
    if (className) e.className = className;
    if (text !== undefined) e.textContent = text;
    return e;
  }

  function button(label, className, ariaLabel, onClick) {
    const b = el("button", "btn " + className, label);
    b.type = "button";
    if (ariaLabel) {
      b.setAttribute("aria-label", ariaLabel);
      b.title = ariaLabel;
    }
    b.addEventListener("click", onClick);
    return b;
  }

  function isDirty() {
    return s !== null && JSON.stringify(s) !== saved;
  }

  // ---------- üzenetsáv ----------

  function setMsg(text, kind) {
    els.saveMsg.textContent = text || "";
    els.saveMsg.className = "save-msg" + (kind ? " " + kind : "");
  }

  function updateSaveState() {
    const dirty = isDirty();
    els.save.disabled = !dirty || saving;
    if (dirty && !saving && !els.saveMsg.classList.contains("error")) {
      setMsg("Nem mentett változások.", "pending");
    }
    if (!dirty && els.saveMsg.classList.contains("pending")) {
      setMsg("");
    }
  }

  // ---------- kijelző mezők ----------

  function fillFields() {
    els.title.value = s.title || "";
    els.refreshSeconds.value = s.refreshSeconds;
    els.minutesAfter.value = s.minutesAfter;
    els.maxDepartures.value = s.maxDepartures;
  }

  function bindNumber(input, key) {
    input.addEventListener("input", () => {
      const v = parseInt(input.value, 10);
      // Üres vagy hibás mezőnél NaN-t küldenénk; a 0-t a szerver érthető üzenettel elutasítja.
      s[key] = Number.isFinite(v) ? v : 0;
      clearError();
      updateSaveState();
    });
  }

  els.title.addEventListener("input", () => {
    s.title = els.title.value;
    clearError();
    updateSaveState();
  });
  bindNumber(els.refreshSeconds, "refreshSeconds");
  bindNumber(els.minutesAfter, "minutesAfter");
  bindNumber(els.maxDepartures, "maxDepartures");

  function clearError() {
    if (els.saveMsg.classList.contains("error")) setMsg("");
  }

  // ---------- megállólista ----------

  function move(i, delta) {
    const j = i + delta;
    if (j < 0 || j >= s.stops.length) return;
    [s.stops[i], s.stops[j]] = [s.stops[j], s.stops[i]];
    renderStops(j, delta < 0 ? "up" : "down");
    changed();
  }

  function remove(i) {
    s.stops.splice(i, 1);
    renderStops();
    renderResults();
    changed();
  }

  function changed() {
    clearError();
    updateSaveState();
  }

  // focusIndex/focusDir: mozgatás után a fókusz a mozgatott elem gombján marad.
  function renderStops(focusIndex, focusDir) {
    els.stopList.replaceChildren();
    s.stops.forEach((st, i) => {
      const li = el("li", "stop");

      const info = el("div", "stop-info");
      const name = el("div", "stop-name", st.name);
      const meta = el("div", "stop-meta", st.id);
      const label = el("input", "stop-label");
      label.type = "text";
      label.maxLength = 60;
      label.placeholder = "Saját felirat (nem kötelező)";
      label.value = st.label || "";
      label.setAttribute("aria-label", "Saját felirat: " + st.name);
      label.addEventListener("input", () => {
        st.label = label.value;
        changed();
      });
      info.append(name, meta, label);

      const actions = el("div", "stop-actions");
      const up = button("↑", "icon", "Feljebb", () => move(i, -1));
      const down = button("↓", "icon", "Lejjebb", () => move(i, 1));
      const del = button("✕", "icon danger", "Törlés: " + st.name, () => remove(i));
      up.disabled = i === 0;
      down.disabled = i === s.stops.length - 1;
      actions.append(up, down, del);

      li.append(el("span", "stop-num", String(i + 1)), info, actions);
      els.stopList.append(li);

      if (i === focusIndex) {
        const target = focusDir === "up" ? (up.disabled ? down : up) : down.disabled ? up : down;
        target.focus();
      }
    });
    els.stopCount.textContent = s.stops.length ? "(" + s.stops.length + "/" + MAX_STOPS + ")" : "";
    els.noStops.hidden = s.stops.length > 0;
  }

  // ---------- keresés ----------

  let searchTimer = 0;
  let searchCtrl = null;

  els.search.addEventListener("input", () => {
    clearTimeout(searchTimer);
    searchTimer = setTimeout(runSearch, SEARCH_DELAY_MS);
  });
  els.search.addEventListener("keydown", (e) => {
    if (e.key === "Enter") {
      e.preventDefault();
      clearTimeout(searchTimer);
      runSearch();
    }
  });

  async function runSearch() {
    const q = els.search.value.trim();
    if (searchCtrl) searchCtrl.abort();
    if (q.length < 2) {
      lastResults = [];
      els.searchStatus.textContent = q.length ? "Írj be legalább 2 betűt." : "";
      renderResults();
      return;
    }
    searchCtrl = new AbortController();
    els.searchStatus.textContent = "Keresés…";
    try {
      const res = await fetch("/api/stops/search?q=" + encodeURIComponent(q), {
        cache: "no-store",
        signal: searchCtrl.signal,
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error((data && data.error) || "A keresés nem sikerült.");
      lastResults = Array.isArray(data) ? data : [];
      els.searchStatus.textContent = lastResults.length
        ? lastResults.length + " találat"
        : "Nincs találat erre: „" + q + "”.";
    } catch (e) {
      if (e.name === "AbortError") return;
      lastResults = [];
      els.searchStatus.textContent = e.message || "A keresés nem sikerült.";
    }
    renderResults();
  }

  function renderResults() {
    els.results.replaceChildren();
    const ids = new Set(s.stops.map((st) => st.id));
    const full = s.stops.length >= MAX_STOPS;
    for (const r of lastResults) {
      const li = el("li", "result");
      const info = el("div", "result-info");
      info.append(el("div", "stop-name", r.name));
      if (r.group) {
        info.append(el("div", "stop-meta warn", "Csomópont: az összes itteni megálló járatai egyben"));
      }
      if (r.routes && r.routes.length) {
        const MAX_CHIPS = 12;
        const routes = el("div", "routes");
        for (const name of r.routes.slice(0, MAX_CHIPS)) routes.append(el("span", "route-chip", name));
        if (r.routes.length > MAX_CHIPS) {
          const more = el("span", "route-chip more", "+" + (r.routes.length - MAX_CHIPS));
          more.title = r.routes.slice(MAX_CHIPS).join(", ");
          routes.append(more);
        }
        info.append(routes);
      }

      let add;
      if (ids.has(r.id)) {
        add = button("Hozzáadva", "secondary", null, () => {});
        add.disabled = true;
      } else {
        add = button("Hozzáad", "primary", "Hozzáadás: " + r.name, () => {
          s.stops.push({ id: r.id, name: r.name, label: "" });
          renderStops();
          renderResults();
          changed();
        });
        add.disabled = full;
        if (full) add.title = "Legfeljebb " + MAX_STOPS + " megálló választható.";
      }
      li.append(info, add);
      els.results.append(li);
    }
  }

  // ---------- betöltés és mentés ----------

  async function load() {
    try {
      const res = await fetch("/api/settings", { cache: "no-store" });
      if (!res.ok) throw new Error("HTTP " + res.status);
      s = await res.json();
      s.stops = s.stops || [];
      saved = JSON.stringify(s);
      fillFields();
      renderStops();
      els.loading.hidden = true;
      els.main.hidden = false;
      els.saveBar.hidden = false;
      updateSaveState();
      // /settings?q=Deák: a keresés előre kitöltve.
      const q = new URLSearchParams(location.search).get("q");
      if (q) {
        els.search.value = q;
        runSearch();
      }
    } catch (e) {
      els.loading.textContent = "A beállítások nem tölthetők be. Fut a myfutar program? (" + e.message + ")";
      els.loading.classList.add("error");
    }
  }

  async function save() {
    if (!isDirty() || saving) return;
    saving = true;
    els.save.disabled = true;
    setMsg("Mentés…", "pending");
    try {
      const res = await fetch("/api/settings", {
        method: "PUT",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(s),
      });
      const data = await res.json().catch(() => null);
      if (!res.ok) throw new Error((data && data.error) || "A mentés nem sikerült (HTTP " + res.status + ").");
      // A szerver a normalizált (pl. levágott szóközű) értéket adja vissza.
      s = data;
      s.stops = s.stops || [];
      saved = JSON.stringify(s);
      fillFields();
      renderStops();
      renderResults();
      setMsg("Mentve. A monitor a következő frissítéskor átvált.", "ok");
    } catch (e) {
      setMsg(e.message || "A mentés nem sikerült.", "error");
    } finally {
      saving = false;
      updateSaveState();
    }
  }

  els.save.addEventListener("click", save);

  // Nem mentett változásnál figyelmeztet az oldal elhagyása előtt.
  window.addEventListener("beforeunload", (e) => {
    if (isDirty()) {
      e.preventDefault();
      e.returnValue = "";
    }
  });

  load();
})();
