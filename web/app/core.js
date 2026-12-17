"use strict";

/* NetRunner – frontend: utilità (DOM, API, dialoghi), temi, stato dell'interfaccia e link alle note.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- utilità

const $ = (sel, root = document) => root.querySelector(sel);

/** Crea un elemento DOM. I testi passano sempre da textContent: niente innerHTML con dati. */
function h(tag, props, ...children) {
  const el = document.createElement(tag);
  for (const [k, v] of Object.entries(props || {})) {
    if (v == null || v === false) continue;
    if (k === "class") el.className = v;
    else if (k === "dataset") Object.assign(el.dataset, v);
    else if (k === "style") el.style.cssText = v;
    else if (k.startsWith("on")) el.addEventListener(k.slice(2), v);
    else if (k === "value") el.value = v;
    else if (k === "checked") el.checked = !!v;
    else if (v === true) el.setAttribute(k, "");
    else el.setAttribute(k, v);
  }
  for (const c of children.flat(Infinity)) {
    if (c == null || c === false) continue;
    el.append(c instanceof Node ? c : String(c));
  }
  return el;
}

class ApiError extends Error {
  constructor(message, status, data) {
    super(message);
    this.status = status;
    this.data = data || {};
  }
}

/** URL delle API di un server: /api/servers/<id><suffix>. */
function serverURL(id, suffix = "") {
  return "/api/servers/" + encodeURIComponent(id) + suffix;
}

/** Errori per campo restituiti dal backend ({fields:[{field,message}]}) come oggetto. */
function fieldErrors(e) {
  const errs = {};
  for (const f of e.data.fields || []) errs[f.field] = f.message;
  return errs;
}

/**
 * Esegue una richiesta alle API e restituisce la risposta se è andata a buon
 * fine; altrimenti lancia ApiError con il messaggio del backend. Se la
 * richiesta viene annullata (signal) restituisce null.
 */
async function apiFetch(method, path, body, signal) {
  const opts = { method, headers: {}, signal };
  if (body !== undefined) {
    opts.headers["Content-Type"] = "application/json";
    opts.body = JSON.stringify(body);
  }
  let res;
  try {
    res = await fetch(path, opts);
  } catch (e) {
    if (e.name === "AbortError") return null;
    throw new ApiError("NetRunner non risponde: l'applicazione è ancora aperta?", 0);
  }
  if (res.ok) return res;
  let data = null;
  try { data = await res.json(); } catch { /* corpo non JSON */ }
  if (res.status === 401) {
    showBanner("Sessione non valida: rilancia netrunner per riaprire l'interfaccia.");
  }
  throw new ApiError((data && data.error) || `Errore ${res.status}`, res.status, data);
}

/**
 * Modifica i dati: chiama l'API, esegue then (se c'è) e ricarica l'albero.
 * In caso di errore lo mostra e restituisce false; altrimenti true.
 */
async function mutate(method, path, body, then) {
  try {
    const res = await api(method, path, body);
    if (then) then(res);
    await loadTree();
    return true;
  } catch (e) {
    showError(e);
    return false;
  }
}

async function api(method, path, body) {
  const res = await apiFetch(method, path, body);
  if (res.status === 204) return null;
  try { return await res.json(); } catch { return null; /* corpo non JSON */ }
}

let toastTimer = 0;
function toast(msg, kind = "ok") {
  const t = $("#toast");
  t.textContent = msg;
  t.className = "toast " + kind;
  t.hidden = false;
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => { t.hidden = true; }, kind === "error" ? 4500 : 1600);
}

function showError(e) {
  toast(e && e.message ? e.message : String(e), "error");
}

function showBanner(msg, withReload = false) {
  const b = $("#banner");
  if (!msg) { b.hidden = true; b.replaceChildren(); return; }
  b.replaceChildren(h("span", null, msg),
    withReload && h("button", { type: "button", onclick: () => reloadFromDisk() }, "Ricarica"));
  b.hidden = false;
}

async function copyText(text) {
  try {
    await navigator.clipboard.writeText(text);
  } catch {
    // Fallback per browser che negano l'API clipboard.
    const ta = h("textarea", { style: "position:fixed;opacity:0" }, text);
    document.body.append(ta);
    ta.select();
    document.execCommand("copy");
    ta.remove();
  }
  toast("Copiato ✓");
}

/** Colore stabile derivato dal nome del tag. */
function tagStyle(tag) {
  let hash = 0;
  for (const ch of tag.toLowerCase()) hash = (hash * 31 + ch.codePointAt(0)) >>> 0;
  return `--tag-h:${hash % 360}`;
}

/** Icona il cui glifo è definito dal tema (vedi style.css, --ico-*). */
function ico(name) {
  return h("i", { class: "ico ico-" + name, "aria-hidden": "true" });
}

/** Sposta il focus di step posti tra i pulsanti, ricominciando da capo alla fine. */
function moveFocus(btns, step) {
  const i = btns.indexOf(document.activeElement);
  // Se nessuno ha il focus si parte dal primo (in avanti) o dall'ultimo (all'indietro).
  const next = i < 0 ? (step > 0 ? 0 : btns.length - 1) : (i + step + btns.length) % btns.length;
  btns[next]?.focus();
}

/** Finestra di dialogo modale: conferma (input=null) o richiesta di testo. */
function ask({ message, input = null, okLabel = "OK", danger = false, password = false }) {
  const dlg = $("#dlg");
  const inp = $("#dlg-input");
  const ok = $("#dlg-ok");
  $("#dlg-msg").textContent = message;
  ok.textContent = okLabel;
  ok.className = danger ? "danger" : "primary";
  inp.hidden = input === null;
  inp.type = password ? "password" : "text";
  inp.value = input ?? "";
  inp.onkeydown = (e) => {
    if (e.key === "Enter") { e.preventDefault(); dlg.close("ok"); }
  };
  return new Promise((resolve) => {
    dlg.onclose = () => {
      const confirmed = dlg.returnValue === "ok";
      if (input === null) resolve(confirmed);
      else resolve(confirmed ? (password ? inp.value : inp.value.trim()) : null);
      inp.value = ""; // non lasciare passphrase nel DOM
    };
    dlg.returnValue = "";
    dlg.showModal();
    if (input !== null) { inp.focus(); inp.select(); } else ok.focus();
  });
}

// ---------------------------------------------------------------- temi

/** Temi disponibili (da /api/themes: ogni file in web/themes è un tema). */
let themes = [];

function currentTheme() { return document.documentElement.dataset.theme || "neon"; }
function currentDensity() { return document.documentElement.dataset.density || "compatta"; }

function applyTheme(id) {
  if (!themes.some((t) => t.id === id)) return;
  document.documentElement.dataset.theme = id;
  $("#theme-css").href = "themes/" + id + ".css";
  localStorage.setItem("nr.theme", id);
  $("#theme-select").value = id;
  for (const c of document.querySelectorAll(".theme-card")) c.classList.toggle("active", c.dataset.id === id);
}

function applyDensity(d) {
  document.documentElement.dataset.density = d;
  localStorage.setItem("nr.density", d);
  for (const r of document.querySelectorAll("input[name=density]")) r.checked = r.value === d;
}

async function loadThemes() {
  try { themes = await api("GET", "/api/themes"); } catch { themes = []; }
  const sel = $("#theme-select");
  sel.replaceChildren(...themes.map((t) => h("option", { value: t.id, title: t.description }, t.name)));
  sel.value = currentTheme();
  sel.onchange = () => applyTheme(sel.value);
}

// Regolazioni di scala: "Testo" (solo caratteri) e "Interfaccia" (zoom di tutto).
const SCALES = {
  font: { key: "nr.fontScale", css: "--font-scale", min: 0.7, max: 1.6, step: 0.05, label: "Testo" },
  zoom: { key: "nr.uiZoom", css: "--ui-zoom", min: 0.7, max: 1.6, step: 0.1, label: "Interfaccia" },
};

function getScale(kind) {
  const v = parseFloat(localStorage.getItem(SCALES[kind].key));
  return Number.isFinite(v) ? v : 1;
}

function setScale(kind, value) {
  const sc = SCALES[kind];
  const v = Math.round(Math.min(sc.max, Math.max(sc.min, value)) * 100) / 100;
  document.documentElement.style.setProperty(sc.css, String(v));
  localStorage.setItem(sc.key, String(v));
  for (const o of document.querySelectorAll(`output[data-scale="${kind}"]`)) o.value = Math.round(v * 100) + "%";
  return v;
}

function stepScale(kind, dir) {
  const v = setScale(kind, getScale(kind) + dir * SCALES[kind].step);
  toast(`${SCALES[kind].label}: ${Math.round(v * 100)}%`, "info");
}

/** Zoom dell'interfaccia: serve per posizionare elementi fixed (es. menu). */
function uiZoom() { return getScale("zoom"); }

function cycleTheme() {
  if (!themes.length) return;
  const i = themes.findIndex((t) => t.id === currentTheme());
  const next = themes[(i + 1) % themes.length];
  applyTheme(next.id);
  toast("Tema: " + next.name, "info");
}

/** Sezione "Aspetto" delle impostazioni: si applica subito e resta in questo browser. */
function appearanceSection() {
  const cards = themes.map((t) => h("button", {
    type: "button", class: "theme-card" + (t.id === currentTheme() ? " active" : ""), dataset: { id: t.id },
    style: `background:${t.swatches.bg};color:${t.swatches.text};border-color:${t.swatches.accent}`,
    onclick: () => applyTheme(t.id),
  },
  h("strong", { style: `color:${t.swatches.accent}` }, t.name),
  h("span", { class: "small", style: "opacity:.8" }, t.description),
  h("span", { class: "swatches" }, ["bg", "panel", "text", "accent", "accent-2", "st-up", "st-down"]
    .filter((k) => t.swatches[k]).map((k) => h("span", { style: "background:" + t.swatches[k], title: "--" + k })))));
  const radio = (value, label) => h("label", null,
    h("input", { type: "radio", name: "density", value, checked: currentDensity() === value, onchange: () => applyDensity(value) }), " ", label);
  return h("div", null,
    h("h3", null, "Aspetto"),
    h("div", { class: "hint muted" }, "Si applica subito ed è ricordato in questo browser. Alt+T cambia tema al volo."),
    h("div", { class: "theme-grid" }, cards),
    h("div", { class: "field check", style: "display:flex;gap:16px" }, radio("compatta", "Densità compatta"), radio("comoda", "Densità comoda")),
    scaleRow("font", "Alt+ + / Alt+ −  ·  Alt+0 ripristina"),
    scaleRow("zoom", "ingrandisce anche pannelli, pulsanti e spazi"),
    h("div", { class: "field check" }, h("label", null,
      h("input", { type: "checkbox", id: "set-graph", checked: graphEnabled(), onchange: (e) => setGraphEnabled(e.target.checked) }),
      " Grafo dei server sullo sfondo"),
    h("div", { class: "hint muted" }, "Cartelle e server collegati come nell'albero, con il colore del ping. Solo decorativo.")),
    h("div", { class: "field check" }, h("label", null,
      h("input", { type: "checkbox", id: "set-sfx", checked: localStorage.getItem("nr.sfx") === "on", onchange: (e) => localStorage.setItem("nr.sfx", e.target.checked ? "on" : "off") }),
      " Suoni in Netrunner mode"),
    h("div", { class: "hint muted" }, "Effetti sonori sintetizzati dal browser (passaggi del mouse, pannelli, server che cadono). Solo con il tema Netrunner mode.")));
}

function scaleRow(kind, hint) {
  const sc = SCALES[kind];
  return h("div", { class: "scale-row" },
    h("label", null, sc.label),
    h("button", { type: "button", title: "Riduci", "aria-label": sc.label + " più piccolo", onclick: () => setScale(kind, getScale(kind) - sc.step) }, "−"),
    h("output", { dataset: { scale: kind } }, Math.round(getScale(kind) * 100) + "%"),
    h("button", { type: "button", title: "Ingrandisci", "aria-label": sc.label + " più grande", onclick: () => setScale(kind, getScale(kind) + sc.step) }, "+"),
    h("button", { type: "button", title: "Torna al 100%", onclick: () => setScale(kind, 1) }, "100%"),
    h("span", { class: "muted small" }, hint));
}

// ---------------------------------------------------------------- stato

const state = {
  cfg: null,
  version: -1,
  path: "",
  goos: "",
  loadError: "",
  collapsed: new Set(JSON.parse(localStorage.getItem("nr.collapsed") || "[]")),
  query: "",
  tags: new Set(),        // filtri tag attivi (minuscolo)
  selected: null,         // id server selezionato
  mode: "none",           // none | detail | edit | settings | keys | net
  edit: null,             // { isNew, folderId, original, form }
  settings: null,         // bozza delle impostazioni, vedi settings.js
  net: null,              // pannello degli strumenti di rete, vedi openNet
  blockedSchemes: null,   // Set degli schemi vietati nei link (dal backend)
};

// Indici ricostruiti a ogni caricamento.
let serverIndex = new Map(); // id -> { server, folder }
let folderIndex = new Map(); // id -> { folder, parent }
let allTags = [];

function buildIndex() {
  serverIndex = new Map();
  folderIndex = new Map();
  const tags = new Map();
  const visit = (folder, parent) => {
    folderIndex.set(folder.id, { folder, parent });
    for (const s of folder.servers) {
      // Testo della ricerca e tag in minuscolo, preparati una volta per caricamento
      // (stessi campi della ricerca della finestra desktop, desktop.matches).
      serverIndex.set(s.id, {
        server: s, folder,
        hay: [s.name, s.host, s.user, s.notes, s.link || "", ...s.tags].join("\n").toLowerCase(),
        tags: new Set(s.tags.map((t) => t.toLowerCase())),
      });
      for (const t of s.tags) if (!tags.has(t.toLowerCase())) tags.set(t.toLowerCase(), t);
    }
    for (const f of folder.folders) visit(f, folder);
  };
  visit(state.cfg.root, null);
  allTags = [...tags.values()].sort((a, b) => a.localeCompare(b));
}

function saveCollapsed() {
  localStorage.setItem("nr.collapsed", JSON.stringify([...state.collapsed]));
}

/** Riapre una cartella (es. perché ci è appena finito dentro qualcosa). */
function expandFolder(id) {
  state.collapsed.delete(id);
  saveCollapsed();
}

/** Tutti i server, di ogni cartella. */
function allServers() {
  return [...serverIndex.values()].map((e) => e.server);
}

/** true se folderId è ancestorId o una sua discendente. */
function isInside(folderId, ancestorId) {
  for (let id = folderId; id != null;) {
    if (id === ancestorId) return true;
    const entry = folderIndex.get(id);
    id = entry && entry.parent ? entry.parent.id : null;
  }
  return false;
}

function launcherName(id) {
  const l = state.cfg.launchers.find((x) => x.id === id);
  return l ? l.name : id;
}

/** Protocolli supportati (stesso elenco e stesse porte di store/model.go). */
const PROTOCOLS = [
  { id: "ssh", label: "SSH", port: 22 },
  { id: "rdp", label: "RDP", port: 3389 },
  { id: "telnet", label: "Telnet", port: 23 },
  { id: "ftp", label: "FTP", port: 21 },
  { id: "http", label: "HTTP", port: 80 },
  { id: "https", label: "HTTPS", port: 443 },
  { id: "vnc", label: "VNC", port: 5900 },
  { id: "serial", label: "Seriale", port: 0 },
  { id: "local", label: "Locale", port: 0 },
];
const protoLabel = (id) => PROTOCOLS.find((p) => p.id === id)?.label || id.toUpperCase();
const isWeb = (proto) => proto === "http" || proto === "https";
/** false per seriale e terminale locale: niente porta, utente, ping e strumenti di rete. */
const isNetwork = (proto) => proto !== "serial" && proto !== "local";

/** Destinazione mostrata sulla riga: [user@]host:porta[/percorso], oppure COM3 · 9600 baud. */
function targetText(s) {
  if (s.protocol === "serial") return `${s.host} · ${s.baud} baud`;
  if (s.protocol === "local") return s.host || "cartella predefinita";
  return (s.user ? s.user + "@" : "") + s.host + ":" + s.port + (isWeb(s.protocol) ? s.path || "" : "");
}

function effectiveLauncher(s) {
  return s.launcher || state.cfg.settings.defaultLauncher[s.protocol] || "";
}

// ---------------------------------------------------------------- link alle note

function linkScheme(url) {
  const m = /^([A-Za-z][A-Za-z0-9+.-]*):/.exec(url || "");
  return m ? m[1].toLowerCase() : "";
}

/** Nome leggibile della destinazione di un link alle note. */
function linkLabel(url) {
  const scheme = linkScheme(url);
  if (scheme === "http" || scheme === "https") {
    try { return new URL(url).host; } catch { return "pagina web"; }
  }
  return scheme.charAt(0).toUpperCase() + scheme.slice(1);
}

/**
 * Link alle note: lo apre il browser. Le pagine web in una nuova scheda; i link
 * di un'app (obsidian://…) passano al sistema, che chiede conferma la prima volta.
 */
function noteLink(url, { text = false } = {}) {
  const scheme = linkScheme(url);
  // Seconda difesa al momento di mostrare il link: la validazione vera è nel
  // backend, che manda anche l'elenco degli schemi vietati (blockedSchemes).
  if (!scheme || !state.blockedSchemes || state.blockedSchemes.has(scheme)) return h("span", { class: "muted" }, url);
  const web = scheme === "http" || scheme === "https";
  return h("a", {
    class: "note-link", href: url, dataset: { action: "link" },
    title: "Apri note: " + url, "aria-label": "Apri note in " + linkLabel(url),
    ...(web ? { target: "_blank", rel: "noopener noreferrer" } : {}),
  }, ico("link"), text ? " " + linkLabel(url) : null);
}

function linkCell(s) {
  return h("span", { class: "lnk" }, s.link ? noteLink(s.link) : null);
}
