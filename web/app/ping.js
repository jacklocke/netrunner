"use strict";

/* NetRunner – frontend: stato dei ping ed eventi dal server (SSE).
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- ping

const pingState = new Map(); // id -> { state, latencyMs, checkedAt, error }

/** Ping spento per tutti i server in Impostazioni. */
function pingsDisabled() {
  return !!(state.cfg && state.cfg.settings.pingDisabled);
}

function pingInfo(s) {
  if (!s.ping || pingsDisabled()) return { state: "off" };
  return pingState.get(s.id) || { state: "unknown" };
}

/** Latenza leggibile: "<1 ms" sotto il millisecondo (il campo è omesso quando è ~0). */
function fmtLatency(ms = 0) {
  return (ms < 1 ? "<1" : Math.round(ms)) + " ms";
}

function pingText(s) {
  const p = pingInfo(s);
  const when = p.checkedAt ? " · " + new Date(p.checkedAt).toLocaleTimeString() : "";
  switch (p.state) {
    case "up": return `risponde (${fmtLatency(p.latencyMs)})${when}`;
    case "down": return `non risponde${p.error && p.error !== "nessuna risposta" ? " — " + p.error : ""}${when}`;
    case "off": return pingsDisabled() ? "disattivato nelle impostazioni" : "disattivato";
    default: return "non ancora controllato";
  }
}

const DOT_CLASS = { up: "green", down: "red", off: "gray", unknown: "gray" };

function pingDot(s) {
  const p = pingInfo(s);
  return h("span", { class: "dot " + (DOT_CLASS[p.state] || "gray") + (p.state === "unknown" ? " pending" : ""), title: "Ping: " + pingText(s), dataset: { pingId: s.id } });
}

/** Colonna "Ping" della tabella: latenza, "—" se non risponde, vuota se disattivato. */
function latencyCell(s) {
  const p = pingInfo(s);
  let text = "", cls = "lat";
  if (p.state === "up") { text = fmtLatency(p.latencyMs); cls += " up"; }
  else if (p.state === "down") { text = "down"; cls += " down"; }
  else if (p.state === "unknown") text = "…";
  return h("span", { class: cls, title: "Ping: " + pingText(s), dataset: { latId: s.id } }, text);
}

/** Aggiorna pallini e dettaglio senza ricreare l'albero. */
function applyPing(res) {
  const prev = pingState.get(res.id)?.state;
  pingState.set(res.id, res);
  graphPing(res);
  document.dispatchEvent(new CustomEvent("nr:ping", { detail: { res, prev } }));
  const entry = serverIndex.get(res.id);
  if (!entry) return;
  const s = entry.server;
  for (const dot of document.querySelectorAll(`.dot[data-ping-id="${CSS.escape(res.id)}"]`)) {
    dot.replaceWith(pingDot(s));
  }
  for (const cell of document.querySelectorAll(`.lat[data-lat-id="${CSS.escape(res.id)}"]`)) {
    cell.replaceWith(latencyCell(s));
  }
  const status = document.querySelector(`.ping-status[data-id="${CSS.escape(res.id)}"]`);
  if (status) status.replaceChildren(pingDot(s), " ", pingText(s));
}

async function pingAll() {
  try {
    await api("POST", "/api/ping");
    toast("Ping in corso…", "info");
  } catch (e) { showError(e); }
}

async function pingOne(id) {
  try {
    applyPing(await api("POST", serverURL(id, "/ping")));
  } catch (e) { showError(e); }
}

// ---------------------------------------------------------------- eventi dal server (SSE)

let events = null;
let eventsLost = false;

function connectEvents() {
  events = new EventSource("/api/events");
  events.addEventListener("ping", (e) => applyPing(JSON.parse(e.data)));
  events.addEventListener("tree", (e) => {
    const { version } = JSON.parse(e.data);
    if (version !== state.version) poll();
  });
  events.addEventListener("open", () => {
    if (eventsLost) {
      eventsLost = false;
      showBanner(state.loadError ? state.loadError : "", !!state.loadError);
      poll();
    }
  });
  events.addEventListener("error", () => {
    // EventSource riprova da solo; intanto avvisiamo.
    eventsLost = true;
    showBanner("Collegamento con NetRunner interrotto: l'applicazione è ancora aperta? Riprovo…");
  });
}
