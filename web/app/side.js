"use strict";

/* NetRunner – frontend: pannello laterale: dettaglio e modifica del server.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- pannello laterale

function renderSide() {
  const side = $("#side");
  if (state.mode === "edit" && state.edit) return; // il modulo è gestito a parte
  if (state.mode === "settings" || state.mode === "keys" || state.mode === "net") return;
  if (state.mode === "detail" && state.selected && serverIndex.has(state.selected)) {
    side.replaceChildren(detailView(serverIndex.get(state.selected).server));
    return;
  }
  side.replaceChildren(h("div", { class: "empty muted" }, "Seleziona un server per vederne i dettagli."),
    h("div", { class: "datafile" },
      h("div", { class: "muted" }, "File dati (da portare su un altro PC):"),
      h("code", null, state.path),
      copyBtn(state.path, "Copia percorso")));
}

/** Riga etichetta / valore / pulsante copia delle liste di dettaglio (dl.dlist). */
function drow(label, value, { copy = true, cls = "" } = {}) {
  const empty = value === "" || value == null;
  return h("div", { class: "drow" },
    h("dt", null, label),
    h("dd", { class: cls }, empty ? h("span", { class: "muted" }, "—") : value),
    h("div", null, copy && !empty ? copyBtn(value, "Copia " + label.toLowerCase()) : null));
}

/**
 * Campo di un modulo: etichetta, controllo, suggerimento facoltativo e riga
 * d'errore. field è la chiave con cui il backend segnala gli errori (data-field);
 * l'etichetta punta al controllo tramite il suo id (o quello del primo
 * elemento interno che ne ha uno, per i controlli composti).
 */
function formField(field, label, control, hint) {
  return h("div", { class: "field", dataset: { field } },
    h("label", { for: control.id || control.querySelector("[id]")?.id || null }, label), control,
    hint && h("div", { class: "hint muted" }, hint),
    h("div", { class: "err" }));
}

function copyBtn(text, title = "Copia") {
  return h("button", { type: "button", class: "icon", title, "aria-label": title, onclick: () => copyText(String(text)) }, ico("copy"));
}

function detailView(s) {
  const folder = serverIndex.get(s.id).folder;
  const row = (label, value, copy = true, cls = "") => drow(label, value, { copy, cls });
  const launcherId = effectiveLauncher(s);
  return h("div", { class: "detail" },
    h("div", { class: "detail-head" },
      h("h2", null, s.name),
      copyBtn(s.name, "Copia nome"),
      h("button", { type: "button", class: "icon", title: "Modifica (F2)", "aria-label": "Modifica", onclick: () => selectServer(s.id, "edit") }, ico("edit"))),
    h("div", { class: "muted small" }, "In: ", folderPath(folder)),
    h("dl", { class: "dlist" },
      row("Protocollo", protoLabel(s.protocol), false),
      row(s.protocol === "serial" ? "Porta seriale" : s.protocol === "local" ? "Cartella" : "Host", s.host),
      s.protocol === "serial" && row("Velocità (baud)", String(s.baud)),
      isNetwork(s.protocol) && row("Porta", String(s.port)),
      isWeb(s.protocol) && row("Percorso", s.path || ""),
      isWeb(s.protocol) && row("URL", `${s.protocol}://${s.host}:${s.port}${s.path || ""}`),
      isNetwork(s.protocol) && row("Utente", s.user),
      s.protocol === "ssh" && row("Chiave", s.key, false),
      row("Launcher", (s.launcher ? "" : "Predefinito: ") + launcherName(launcherId), false),
      isNetwork(s.protocol) && h("div", { class: "drow" },
        h("dt", null, "Ping"),
        h("dd", { class: "ping-status", dataset: { id: s.id } }, pingDot(s), " ", pingText(s)),
        h("div", null, s.ping && !pingsDisabled() && h("button", { type: "button", class: "icon", title: "Aggiorna ora", "aria-label": "Aggiorna ping ora", onclick: () => pingOne(s.id) }, ico("ping")))),
      row("Tag", s.tags.length ? h("span", { class: "chips" }, s.tags.map((t) =>
        h("button", { type: "button", class: "chip", style: tagStyle(t), onclick: () => toggleTag(t) }, t))) : "", false),
      row("Note", s.notes, true, "notes"),
      s.link && h("div", { class: "drow" },
        h("dt", null, "Link note"),
        h("dd", { class: "link" }, noteLink(s.link, { text: true })),
        h("div", null, copyBtn(s.link, "Copia link"))),
      s.mac && row("MAC", s.mac)),
    commandBox(s),
    h("div", { class: "buttons" },
      h("span", { class: "split" },
        h("button", { type: "button", class: "primary", onclick: () => connect(s.id) }, "Connetti"),
        h("button", { type: "button", class: "primary", title: "Connetti con un altro client", "aria-label": "Connetti con…", "aria-haspopup": "menu",
          onclick: (e) => openConnectMenu(s, e.currentTarget) }, "▾")),
      h("button", { type: "button", onclick: () => selectServer(s.id, "edit") }, ico("edit"), "Modifica"),
      h("button", { type: "button", onclick: () => duplicateServer(s.id) }, "Duplica"),
      h("button", { type: "button", title: "Sposta in un'altra cartella", onclick: () => moveServerDialog(s.id) }, ico("folder"), "Sposta…"),
      isNetwork(s.protocol) && h("button", { type: "button", title: "Porte, DNS, percorso, certificato e ping verso " + s.host, onclick: () => openNet({ host: s.host, serverId: s.id }) }, ico("net"), "Strumenti di rete"),
      s.mac && h("button", { type: "button", title: "Accendi con Wake-on-LAN (" + s.mac + ")", onclick: () => wakeServer(s.id) }, "Accendi (WoL)"),
      s.protocol === "ssh" && h("button", { type: "button", onclick: () => installKeyDialog({ serverId: s.id }) }, ico("key"), "Installa chiave…"),
      s.protocol === "ssh" && s.key && h("button", { type: "button", title: "Verifica che l'accesso con la chiave " + s.key + " funzioni senza password", onclick: () => testKey(s.id) }, "Prova accesso con chiave"),
      h("button", { type: "button", class: "danger", onclick: () => deleteServer(s.id) }, "Elimina")));
}

/** Riquadro con il comando completo del launcher (e la variante ssh), da copiare. */
function commandBox(s) {
  const box = h("div", { class: "cmdbox" }, h("div", { class: "muted small" }, "Caricamento comando…"));
  api("GET", serverURL(s.id, "/command")).then((info) => {
    if (!box.isConnected) return;
    const line = (label, cmd, btnLabel) => h("div", { class: "cmd" },
      h("div", { class: "muted small" }, label),
      h("div", { class: "cmd-row" },
        h("code", null, cmd),
        h("button", { type: "button", onclick: () => copyText(cmd) }, ico("copy"), btnLabel)));
    box.replaceChildren(
      info.error
        ? h("div", { class: "err" }, info.error)
        : line("Comando (" + info.launcherName + ")", info.command, "Copia comando"),
      info.sshCommand && info.sshCommand !== info.command && line("Variante OpenSSH", info.sshCommand, "Copia ssh"));
  }).catch((e) => { if (box.isConnected) box.replaceChildren(h("div", { class: "err" }, e.message)); });
  return box;
}

function folderPath(folder) {
  const names = [];
  for (let f = folder; f && f.id; f = folderIndex.get(f.id).parent) names.unshift(f.name);
  return names.length ? names.join(" / ") : "(radice)";
}

// ---------------------------------------------------------------- modifica server

function blankServer() {
  return { id: "", name: "", protocol: "ssh", host: "", port: 22, user: "", key: "", launcher: "", tags: [], ping: true, notes: "", link: "", mac: "", path: "", baud: 0 };
}

/** Cartella in cui proporre un server nuovo: quella del server selezionato, o la radice. */
function folderForNew() {
  return serverIndex.get(state.selected)?.folder.id || "";
}

/** Nuovo server nella cartella indicata; prefill precompila i campi (es. dalla scansione delle porte). */
function newServer(folderId, prefill) {
  leaveEdit().then((ok) => {
    if (!ok) return;
    state.selected = null;
    state.mode = "edit";
    state.edit = { isNew: true, folderId: folderId || "", original: { ...blankServer(), ...prefill } };
    renderTree();
    renderEditForm();
  });
}

function startEdit(id) {
  const s = serverIndex.get(id).server;
  state.mode = "edit";
  state.edit = { isNew: false, folderId: serverIndex.get(id).folder.id, original: structuredClone(s) };
  renderEditForm();
}

/** Torna al dettaglio del server selezionato (o al pannello vuoto). */
function backToDetail() {
  state.mode = state.selected ? "detail" : "none";
}

/** Se c'è un modulo con modifiche non salvate chiede conferma prima di abbandonarlo. */
async function leaveEdit() {
  if (state.mode === "net") {
    closeNet();
    backToDetail();
    return true;
  }
  if (state.mode === "keys") {
    backToDetail();
    return true;
  }
  if (state.mode === "settings") {
    if (settingsDirty() && !(await ask({ message: "Le impostazioni non sono state salvate. Scartare le modifiche?", okLabel: "Scarta", danger: true }))) return false;
    state.settings = null;
    backToDetail();
    return true;
  }
  if (state.mode !== "edit" || !state.edit || !state.edit.form) return true;
  if (!isDirty()) { state.edit = null; backToDetail(); return true; }
  const ok = await ask({ message: "Ci sono modifiche non salvate. Scartarle?", okLabel: "Scarta", danger: true });
  if (ok) { state.edit = null; backToDetail(); }
  return ok;
}

function comparable(s) {
  return JSON.stringify([s.name, s.protocol, s.host, Number(s.port), s.user, s.key, s.launcher, s.tags, s.ping, s.notes, s.link || "", s.mac || "", s.path || "", Number(s.baud) || 0]);
}

function isDirty() {
  return state.edit && state.edit.form && comparable(state.edit.form.read()) !== comparable(state.edit.original);
}

const defaultPort = (proto) => PROTOCOLS.find((p) => p.id === proto)?.port ?? 22;

/**
 * Controlli immediati lato client, solo quelli semplici: le regole complete
 * (formato di host, utente, chiave e link) le applica il backend, che
 * restituisce gli errori per campo mostrati nello stesso modo. Così le regole
 * esistono in un posto solo (store/validate.go).
 */
function validateServer(s) {
  const err = {};
  if (!s.name) err.name = "Nome obbligatorio";
  const serial = s.protocol === "serial";
  const local = s.protocol === "local";
  if (!s.host && !local) err.host = serial ? "Porta seriale obbligatoria (es. COM3)" : "Host obbligatorio";
  else if (s.host.startsWith("-")) err.host = "Il valore non può iniziare con '-'";
  if (local) {
    // nessuna porta: la cartella la controlla il backend
  } else if (serial) {
    if (!Number.isInteger(s.baud) || s.baud < 50 || s.baud > 4000000) err.baud = "Indica la velocità in baud (es. 9600 o 115200)";
  } else if (!Number.isInteger(s.port) || s.port < 1 || s.port > 65535) err.port = "La porta deve essere tra 1 e 65535";
  if (s.path && !s.path.startsWith("/")) err.path = "Il percorso deve iniziare con '/'";
  if (s.user.startsWith("-")) err.user = "L'utente non può iniziare con '-'";
  return err;
}

function renderEditForm() {
  const ed = state.edit;
  const s = ed.original;
  const side = $("#side");

  const field = formField;

  const name = h("input", { id: "f-name", type: "text", value: s.name, autocomplete: "off", required: true });
  const protocol = h("select", { id: "f-protocol" },
    PROTOCOLS.map((p) => h("option", { value: p.id, selected: s.protocol === p.id }, p.label)));
  const host = h("input", { id: "f-host", type: "text", value: s.host, autocomplete: "off", spellcheck: "false" });
  const port = h("input", { id: "f-port", type: "number", min: "1", max: "65535", value: String(s.port || defaultPort(s.protocol)) });
  const user = h("input", { id: "f-user", type: "text", value: s.user, autocomplete: "off", spellcheck: "false" });
  const baud = h("input", { id: "f-baud", type: "number", min: "50", max: "4000000", list: "baud-rates", value: String(s.baud || 9600) });
  const baudList = h("datalist", { id: "baud-rates" }, [1200, 2400, 4800, 9600, 19200, 38400, 57600, 115200].map((b) => h("option", { value: String(b) })));
  const path = h("input", { id: "f-path", type: "text", value: s.path || "", autocomplete: "off", spellcheck: "false", placeholder: "/ui/#/login" });

  // Chiavi: menu con quelle trovate in ~/.ssh (caricate in modo asincrono).
  const key = keySelect(s.key);

  const launcher = h("select", { id: "f-launcher" });
  const fillLaunchers = () => {
    const proto = protocol.value;
    const current = launcher.value || s.launcher;
    const def = state.cfg.settings.defaultLauncher[proto];
    const opts = state.cfg.launchers.filter((l) => l.protocol === proto && (!l.os || l.os === state.goos || l.id === current));
    loadLauncherStatus().then(() => {
      for (const o of launcher.options) {
        const st = launcherStatusCache.get(o.value);
        if (st && !st.installed && !o.textContent.endsWith(")")) o.textContent += " (non installato)";
      }
    }).catch(() => {});
    launcher.replaceChildren(
      h("option", { value: "" }, "Predefinito" + (def ? ` (${launcherName(def)})` : "")),
      ...opts.map((l) => h("option", { value: l.id, selected: l.id === current }, l.name)));
    if (!opts.some((l) => l.id === current)) launcher.value = "";
  };
  fillLaunchers();

  const tags = tagInput(s.tags);
  const ping = h("input", { id: "f-ping", type: "checkbox", checked: s.ping });
  const notes = h("textarea", { id: "f-notes", rows: "4" }, s.notes);
  const mac = h("input", { id: "f-mac", type: "text", value: s.mac || "", spellcheck: "false", placeholder: "aa:bb:cc:dd:ee:ff" });
  const link = h("input", { id: "f-link", type: "text", value: s.link || "", spellcheck: "false", placeholder: "https://wiki/... oppure obsidian://open?vault=...&file=..." });

  const keyField = field("key", "Chiave SSH", h("div", null, key), "Chiavi trovate in ~/.ssh · creane una dal pannello Chiavi");
  const portField = field("port", "Porta", port);
  const baudField = field("baud", "Velocità (baud)", h("div", null, baud, baudList));
  const hostField = field("host", "Host", host, "Hostname o indirizzo IP");
  const userField = field("user", "Utente", user);
  const pathField = field("path", "Percorso", path, "Facoltativo: la parte dopo host:porta, es. /ui/#/login");
  const pingField = h("div", { class: "field check" }, h("label", null, ping, " Controlla con ping"),
    pingsDisabled() && h("span", { class: "muted small" }, " · ora il ping è spento per tutti nelle Impostazioni"));

  const syncProtocol = (prev) => {
    const proto = protocol.value;
    const serial = proto === "serial";
    const local = proto === "local";
    const net = isNetwork(proto);
    const p = Number(port.value);
    if (net && (!port.value || p === 0 || p === defaultPort(prev))) port.value = String(defaultPort(proto));
    keyField.hidden = proto !== "ssh";
    portField.hidden = !net;
    baudField.hidden = !serial;
    userField.hidden = !net;
    pathField.hidden = !isWeb(proto);
    pingField.hidden = !net;
    hostField.querySelector("label").textContent = serial ? "Porta seriale" : local ? "Cartella" : "Host";
    hostField.querySelector(".hint").textContent = serial ? "COM3 su Windows, /dev/ttyUSB0 su Linux e macOS"
      : local ? "Facoltativa: cartella in cui aprire il terminale, es. C:\\Users\\nome, %USERPROFILE%\\Desktop o ~"
      : "Hostname o indirizzo IP";
    host.placeholder = serial ? "COM3" : local ? "~" : "";
    user.placeholder = proto === "rdp" ? "gestito da mstsc (opzionale)" : "predefinito del client";
    fillLaunchers();
  };
  let prevProto = protocol.value;
  protocol.addEventListener("change", () => { syncProtocol(prevProto); prevProto = protocol.value; });
  syncProtocol(prevProto);

  const read = () => ({
    name: name.value.trim(),
    protocol: protocol.value,
    host: host.value.trim(),
    port: !isNetwork(protocol.value) || port.value === "" ? 0 : Number(port.value),
    user: isNetwork(protocol.value) ? user.value.trim() : "",
    key: protocol.value === "ssh" ? key.value.trim() : "",
    path: isWeb(protocol.value) ? path.value.trim() : "",
    baud: protocol.value === "serial" ? Number(baud.value) || 0 : 0,
    launcher: launcher.value,
    tags: tags.values(),
    ping: ping.checked,
    notes: notes.value.replace(/\s+$/, ""),
    link: link.value.trim(),
    mac: mac.value.trim(),
  });

  const form = h("form", { class: "edit", novalidate: true, autocomplete: "off" },
    h("h2", null, ed.isNew ? "Nuovo server" : "Modifica server"),
    ed.isNew && h("div", { class: "muted small" }, "In: ", folderPath(folderIndex.get(ed.folderId)?.folder || state.cfg.root)),
    h("div", { class: "form-error err" }),
    field("name", "Nome", name),
    h("div", { class: "grid2" },
      field("protocol", "Protocollo", protocol),
      portField, baudField),
    hostField,
    pathField,
    userField,
    keyField,
    field("launcher", "Launcher", launcher),
    field("tags", "Tag", tags.el, "Invio o virgola per aggiungere"),
    pingField,
    field("notes", "Note", notes),
    field("link", "Link note", link, "Pagina web (DokuWiki, Confluence…) o link di un'app (obsidian://, onenote:…). Si apre dall'icona sulla riga."),
    field("mac", "MAC (Wake-on-LAN)", mac, "Facoltativo: serve per accendere il server dalla rete locale"),
    h("div", { class: "buttons" },
      h("button", { type: "submit", class: "primary" }, "Salva"),
      h("button", { type: "button", onclick: cancelEdit }, "Annulla"),
      !ed.isNew && h("button", { type: "button", onclick: () => duplicateFromEdit() }, "Duplica"),
      !ed.isNew && h("button", { type: "button", class: "danger", onclick: () => deleteServer(s.id) }, "Elimina")),
    h("div", { class: "hint muted" }, "Ctrl+Invio salva · Esc annulla"));

  form.addEventListener("submit", (e) => { e.preventDefault(); saveEdit(); });
  form.addEventListener("keydown", (e) => {
    if (e.key === "Enter" && (e.ctrlKey || e.metaKey)) { e.preventDefault(); saveEdit(); }
  });

  ed.form = { el: form, read };
  side.replaceChildren(form);
  name.focus();
}

function showFieldErrors(form, errors, general = "") {
  for (const f of form.querySelectorAll(".field")) {
    const msg = errors[f.dataset.field];
    f.classList.toggle("invalid", !!msg);
    const box = f.querySelector(".err");
    if (box) box.textContent = msg || "";
  }
  form.querySelector(".form-error").textContent = general;
  const first = form.querySelector(".field.invalid input, .field.invalid select, .field.invalid textarea");
  if (first) first.focus();
}

async function saveEdit() {
  const ed = state.edit;
  const s = ed.form.read();
  const errors = validateServer(s);
  if (Object.keys(errors).length) { showFieldErrors(ed.form.el, errors, "Controlla i campi evidenziati"); return; }
  try {
    let saved;
    if (ed.isNew) saved = await api("POST", "/api/servers", { folderId: ed.folderId, server: s });
    else saved = await api("PUT", serverURL(ed.original.id), s);
    state.edit = null;
    state.mode = "detail";
    state.selected = saved.id;
    await loadTree();
    toast("Salvato ✓");
    const row = tree.querySelector(`.row.server[data-id="${CSS.escape(saved.id)}"]`);
    if (row) { row.scrollIntoView({ block: "nearest" }); }
  } catch (e) {
    showFieldErrors(ed.form.el, fieldErrors(e), e.message);
  }
}

function cancelEdit() {
  const wasNew = state.edit && state.edit.isNew;
  state.edit = null;
  state.mode = !wasNew && state.selected ? "detail" : "none";
  renderSide();
  const row = state.selected && tree.querySelector(`.row.server[data-id="${CSS.escape(state.selected)}"]`);
  if (row) row.focus();
}

async function duplicateFromEdit() {
  const id = state.edit.original.id;
  if (isDirty() && !(await ask({ message: "La copia sarà fatta dalla versione salvata: le modifiche non salvate andranno perse. Continuare?", okLabel: "Duplica" }))) return;
  await duplicateServer(id);
}

/** Input a chip per i tag, con suggerimenti dai tag esistenti. */
function tagInput(initial) {
  const values = [...initial];
  const input = h("input", { id: "f-tags", type: "text", list: "dl-tags", autocomplete: "off", placeholder: "aggiungi tag…" });
  const list = h("datalist", { id: "dl-tags" });
  const chips = h("span", { class: "chips" });
  const el = h("div", { class: "tag-input", onclick: (e) => { if (e.target === el) input.focus(); } }, chips, input, list);

  const refresh = () => {
    chips.replaceChildren(...values.map((t, i) =>
      h("span", { class: "chip", style: tagStyle(t) }, t,
        h("button", { type: "button", class: "chip-x", title: "Rimuovi " + t, "aria-label": "Rimuovi " + t,
          onclick: () => { values.splice(i, 1); refresh(); input.focus(); } }, "×"))));
    const lower = new Set(values.map((v) => v.toLowerCase()));
    list.replaceChildren(...allTags.filter((t) => !lower.has(t.toLowerCase())).map((t) => h("option", { value: t })));
  };
  const add = (raw) => {
    for (const part of raw.split(",")) {
      const t = part.trim();
      if (t && !values.some((v) => v.toLowerCase() === t.toLowerCase())) values.push(t);
    }
    input.value = "";
    refresh();
  };
  input.addEventListener("keydown", (e) => {
    if ((e.key === "Enter" || e.key === ",") && input.value.trim()) {
      e.preventDefault();
      e.stopPropagation();
      add(input.value);
    } else if (e.key === "Enter" && !e.ctrlKey) {
      e.preventDefault(); // non inviare il modulo per sbaglio
    } else if (e.key === "Backspace" && !input.value && values.length) {
      values.pop();
      refresh();
    }
  });
  // Selezione di un suggerimento dal datalist.
  input.addEventListener("input", (e) => {
    if (e.inputType === "insertReplacementText" || (!e.inputType && allTags.includes(input.value))) add(input.value);
  });
  input.addEventListener("blur", () => { if (input.value.trim()) add(input.value); });
  refresh();
  return { el, values: () => { if (input.value.trim()) add(input.value); return [...values]; } };
}
