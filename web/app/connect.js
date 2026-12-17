"use strict";

/* NetRunner – frontend: connessione ai server, ssh-agent e menu "Connetti con…".
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- connessione

async function connect(id, launcherId) {
  const s = serverIndex.get(id)?.server;
  if (!s) return;
  try {
    const r = await api("POST", serverURL(id, "/connect"), launcherId ? { launcher: launcherId } : undefined);
    toast(`${r.launcher} → ${s.name}`, "info");
  } catch (e) {
    if (e.data.code === "ppk_required") return offerPPKConversion(id, e);
    if (e.data.code?.startsWith("agent_")) {
      if (await resolveAgentProblem(e)) return connect(id, launcherId);
      return;
    }
    toast(e.message + (e.data.hint ? " — " + e.data.hint : ""), "error");
  }
}

// ---------------------------------------------------------------- ssh-agent

/**
 * Risolve i problemi di ssh-agent emersi durante una connessione o un caricamento:
 * attiva il servizio (UAC) o chiede la passphrase. true = riprovare.
 */
async function resolveAgentProblem(e) {
  const d = e.data;
  if (d.code === "agent_required") {
    if (!d.canEnable) {
      await ask({ message: `Questo client usa ssh-agent per la chiave, ma ssh-agent non è attivo.\n\n${d.hint || ""}` });
      return false;
    }
    const ok = await ask({
      message: "Questo client usa ssh-agent per la chiave, ma ssh-agent non è attivo.\n\n" +
        "NetRunner può attivarlo ora (avvio automatico anche ai prossimi riavvii). Windows chiederà la conferma dell'amministratore.",
      okLabel: "Attiva ssh-agent",
    });
    if (!ok) return false;
    return enableAgent();
  }
  if (d.code === "agent_passphrase" || d.code === "agent_wrong_passphrase") {
    const msg = (d.code === "agent_wrong_passphrase" ? "Passphrase errata. " : "") +
      `La chiave ${d.key} è protetta da passphrase: inseriscila per caricarla in ssh-agent (non viene salvata).`;
    const pass = await ask({ message: msg, input: "", password: true, okLabel: "Carica" });
    if (pass === null) return false;
    try {
      await api("POST", "/api/agent/keys", { key: d.key, passphrase: pass });
      toast(`Chiave ${d.key} caricata in ssh-agent`);
      return true;
    } catch (e2) {
      if (e2.data.code?.startsWith("agent_")) return resolveAgentProblem(e2);
      showError(e2);
      return false;
    }
  }
  toast(e.message, "error");
  return false;
}

async function enableAgent() {
  toast("Conferma la richiesta di Windows…", "info");
  try {
    await api("POST", "/api/agent/enable");
    toast("ssh-agent attivo ✓");
    return true;
  } catch (e) { showError(e); return false; }
}

async function loadKeyIntoAgent(key) {
  try {
    const r = await api("POST", "/api/agent/keys", { key });
    toast(r.alreadyLoaded ? `${key} era già in ssh-agent` : `${key} caricata in ssh-agent ✓`);
    return true;
  } catch (e) {
    if (e.data.code?.startsWith("agent_") && await resolveAgentProblem(e)) return loadKeyIntoAgent(key);
    if (!e.data.code?.startsWith("agent_")) showError(e);
    return false;
  }
}

// ---------------------------------------------------------------- menu "Connetti con…"

let launcherStatusCache = new Map(); // id -> { installed, path, error }
let launcherStatusVersion = -1;

async function loadLauncherStatus() {
  if (launcherStatusVersion === state.version && launcherStatusCache.size) return launcherStatusCache;
  const list = await api("GET", "/api/launchers/status");
  launcherStatusCache = new Map(list.map((x) => [x.id, x]));
  launcherStatusVersion = state.version;
  return launcherStatusCache;
}

/** Menu "Connetti con…": tutti i launcher del protocollo, con lo stato di installazione. */
async function openConnectMenu(s, anchor) {
  closeConnectMenu();
  let status;
  try { status = await loadLauncherStatus(); } catch (e) { showError(e); return; }
  const saved = s.launcher;
  const def = state.cfg.settings.defaultLauncher[s.protocol];
  const items = state.cfg.launchers
    .filter((l) => l.protocol === s.protocol && (!l.os || l.os === state.goos))
    .map((l) => {
      const st = status.get(l.id) || {};
      const tags = [];
      if (l.id === saved) tags.push("salvato");
      else if (!saved && l.id === def) tags.push("predefinito");
      return h("button", {
        type: "button", role: "menuitem", class: "menu-item" + (st.installed ? "" : " missing"),
        title: st.installed ? st.path : st.error,
        onclick: () => { closeConnectMenu(); connect(s.id, l.id); },
      }, h("span", null, l.name), tags.length ? h("span", { class: "muted small" }, " (" + tags.join(", ") + ")") : null,
      h("span", { class: "small " + (st.installed ? "ok" : "bad") }, st.installed ? "✓" : "non installato"));
    });
  if (!items.length) items.push(h("div", { class: "muted small menu-empty" }, "Nessun launcher per " + s.protocol.toUpperCase()));
  items.push(h("button", { type: "button", role: "menuitem", class: "menu-item muted", onclick: () => { closeConnectMenu(); openSettings(); } }, "Gestisci launcher…"));
  const menu = h("div", { class: "menu", role: "menu", id: "connect-menu" }, items);
  document.body.append(menu);
  // Con lo zoom su <html> le coordinate misurate sono "ingrandite": riportiamole.
  const z = uiZoom();
  const r = anchor.getBoundingClientRect();
  const left = Math.max(8, Math.min(r.left, window.innerWidth - menu.offsetWidth * z - 8));
  menu.style.left = (left / z) + "px";
  menu.style.top = ((r.bottom + 4) / z) + "px";
  menu.querySelector("button")?.focus();
  setTimeout(() => document.addEventListener("click", closeConnectMenuOutside), 0);
  menu.addEventListener("keydown", (e) => {
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); closeConnectMenu(); anchor.focus(); }
    else if (e.key === "ArrowDown" || e.key === "ArrowUp") {
      e.preventDefault();
      moveFocus([...menu.querySelectorAll("button")], e.key === "ArrowDown" ? 1 : -1);
    }
  });
}

function closeConnectMenuOutside(e) {
  if (!e.target.closest("#connect-menu")) closeConnectMenu();
}

function closeConnectMenu() {
  document.getElementById("connect-menu")?.remove();
  document.removeEventListener("click", closeConnectMenuOutside);
}

// ---------------------------------------------------------------- chiavi PuTTY

/** PuTTY vuole una chiave .ppk: propone la conversione con PuTTYgen (in un nuovo file). */
async function offerPPKConversion(id, e) {
  if (!e.data.canConvert) {
    await ask({ message: `${e.message}.\n\n${e.data.hint}\n\nPuTTYgen non è stato trovato: installa PuTTY oppure converti la chiave a mano.`, okLabel: "OK" });
    return;
  }
  const ok = await ask({
    message: `${e.message}.\n\nVuoi creare ${e.data.ppkPath} con PuTTYgen?\nLa chiave originale non viene modificata.`,
    okLabel: "Converti",
  });
  if (!ok) return;
  try {
    const r = await api("POST", serverURL(id, "/convert-ppk"));
    if (r.interactive) {
      await ask({ message: r.message + "\n\nPoi premi di nuovo Connetti.", okLabel: "OK" });
    } else {
      toast(r.message);
      connect(id);
    }
  } catch (err) {
    toast(err.message + (err.data.hint ? " — " + err.data.hint : ""), "error");
  }
}
