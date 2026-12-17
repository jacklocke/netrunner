"use strict";

/* NetRunner – frontend: caricamento dei dati, filtro, albero, azioni, tastiera, drag & drop e dialogo Sposta.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- caricamento

function applyTree(data) {
  state.cfg = data.config;
  state.version = data.version;
  state.path = data.path;
  state.goos = data.goos;
  state.blockedSchemes = new Set(data.blockedSchemes || []);
  state.loadError = data.loadError || "";
  $("#btn-ping").hidden = pingsDisabled();
  buildIndex();
  graphRebuild();
  // Tag filtrati che non esistono più.
  for (const t of [...state.tags]) if (!allTags.some((x) => x.toLowerCase() === t)) state.tags.delete(t);
  if (state.selected && !serverIndex.has(state.selected) && state.mode === "detail") {
    state.selected = null;
    state.mode = "none";
  }
  if (state.mode === "edit" && state.edit && !state.edit.isNew && !serverIndex.has(state.edit.original.id)) {
    toast("Il server che stavi modificando è stato eliminato", "error");
    state.edit = null;
    state.selected = null;
    state.mode = "none";
  }
  if (state.mode === "edit" && state.edit && state.edit.isNew && !folderIndex.has(state.edit.folderId)) {
    state.edit.folderId = ""; // la cartella di destinazione non esiste più: si salva nella radice
  }
  showBanner(state.loadError ? state.loadError + " — Correggi il file: finché non è valido le modifiche non vengono salvate." : "", !!state.loadError);
  render();
}

async function loadTree() {
  applyTree(await api("GET", "/api/tree"));
}

async function reloadFromDisk() {
  try {
    applyTree(await api("POST", "/api/reload"));
    toast("File riletto");
  } catch (e) {
    showError(e);
    loadTree().catch(() => {});
  }
}

/** Ricarica l'albero se è cambiato (chiamata dagli eventi SSE "tree"). */
async function poll() {
  try {
    const data = await api("GET", "/api/tree");
    if (data.version !== state.version || (data.loadError || "") !== state.loadError) applyTree(data);
  } catch (e) {
    if (e.status === 0) showBanner(e.message);
  }
}

// ---------------------------------------------------------------- filtro

function queryTokens() {
  return state.query.toLowerCase().split(/\s+/).filter(Boolean);
}

function filtering() {
  return state.query.trim() !== "" || state.tags.size > 0;
}

function serverMatches(s, tokens) {
  const e = serverIndex.get(s.id);
  if (state.tags.size) {
    for (const t of state.tags) if (!e.tags.has(t)) return false;
  }
  if (!tokens.length) return true;
  return tokens.every((t) => e.hay.includes(t));
}

// ---------------------------------------------------------------- render albero

function render() {
  renderTagFilters();
  renderTree();
  renderSide();
}

function renderTagFilters() {
  const box = $("#tag-filters");
  box.replaceChildren(...[...state.tags].map((t) => {
    const label = allTags.find((x) => x.toLowerCase() === t) || t;
    return h("button", { type: "button", class: "chip active", style: tagStyle(label), title: "Rimuovi filtro", onclick: () => toggleTag(label) }, label, " ×");
  }));
}

function toggleTag(tag) {
  const k = tag.toLowerCase();
  if (state.tags.has(k)) state.tags.delete(k); else state.tags.add(k);
  renderTagFilters();
  renderTree();
}

function renderTree() {
  graphDraw(); // il grafo sullo sfondo segue ricerca e filtri
  const tree = $("#tree");
  const focused = document.activeElement && document.activeElement.closest && document.activeElement.closest("#tree .row");
  const focusKey = focused ? focused.dataset.kind + ":" + focused.dataset.id : null;

  const tokens = queryTokens();
  const isFiltering = filtering();
  const memo = new Map();
  const countMatches = (folder) => {
    if (memo.has(folder.id)) return memo.get(folder.id);
    let n = folder.servers.filter((s) => serverMatches(s, tokens)).length;
    for (const f of folder.folders) n += countMatches(f);
    memo.set(folder.id, n);
    return n;
  };

  const rows = [];
  const walk = (folder, depth) => {
    for (const f of folder.folders) {
      if (isFiltering && countMatches(f) === 0) continue;
      const open = isFiltering || !state.collapsed.has(f.id);
      rows.push(folderRow(f, depth, open, isFiltering ? countMatches(f) : countAll(f)));
      if (open) walk(f, depth + 1);
    }
    for (const s of folder.servers) {
      if (isFiltering && !serverMatches(s, tokens)) continue;
      rows.push(serverRow(s, depth));
    }
  };
  walk(state.cfg.root, 0);

  if (!rows.length) {
    rows.push(h("div", { class: "empty muted" },
      isFiltering ? "Nessun server corrisponde alla ricerca." : "Nessun server. Crea una cartella o un server con i pulsanti in alto."));
  }
  tree.replaceChildren(...rows);

  // Navigazione a tastiera "roving": una sola riga raggiungibile con Tab.
  const all = tree.querySelectorAll(".row");
  let target = null;
  if (focusKey) {
    const [kind, id] = focusKey.split(":");
    target = [...all].find((r) => r.dataset.kind === kind && r.dataset.id === id);
  }
  const sel = state.selected && [...all].find((r) => r.dataset.kind === "server" && r.dataset.id === state.selected);
  const tabStop = target || sel || all[0];
  if (tabStop) tabStop.tabIndex = 0;
  if (target) target.focus();
}

function countAll(folder) {
  let n = folder.servers.length;
  for (const f of folder.folders) n += countAll(f);
  return n;
}

function folderRow(f, depth, open, count) {
  return h("div", {
    class: "row folder", role: "treeitem", "aria-expanded": String(open), tabindex: "-1",
    draggable: "true", dataset: { kind: "folder", id: f.id }, style: `--depth:${depth}`,
  },
  h("span", { class: "twisty", dataset: { action: "toggle" } }),
  ico(open ? "folder-open" : "folder"),
  h("span", { class: "name" }, f.name),
  h("span", { class: "count muted" }, String(count)),
  h("span", { class: "row-actions" },
    h("button", { type: "button", title: "Nuovo server qui", dataset: { action: "new-server" } }, ico("add"), "Server"),
    h("button", { type: "button", title: "Nuova sottocartella", dataset: { action: "new-folder" } }, ico("add"), "Cartella"),
    h("button", { type: "button", title: "Rinomina (F2)", "aria-label": "Rinomina", dataset: { action: "rename" } }, ico("edit")),
    h("button", { type: "button", title: "Elimina cartella (Canc)", "aria-label": "Elimina cartella", dataset: { action: "delete-folder" } }, ico("delete"))));
}

function serverRow(s, depth) {
  const target = targetText(s);
  return h("div", {
    class: "row server" + (s.id === state.selected ? " selected" : ""), role: "treeitem", tabindex: "-1",
    "aria-selected": String(s.id === state.selected),
    draggable: "true", dataset: { kind: "server", id: s.id }, style: `--depth:${depth}`,
  },
  pingDot(s),
  h("span", { class: "name", title: s.name }, s.name),
  linkCell(s),
  h("span", { class: "proto " + s.protocol }, s.protocol.toUpperCase()),
  h("span", { class: "host", title: target }, target),
  h("span", { class: "chips" }, s.tags.map((t) =>
    h("button", { type: "button", class: "chip" + (state.tags.has(t.toLowerCase()) ? " active" : ""), style: tagStyle(t), title: "Filtra per " + t, dataset: { action: "tag", tag: t } }, t))),
  latencyCell(s),
  h("span", { class: "row-actions" },
    h("button", { type: "button", title: "Modifica (F2)", "aria-label": "Modifica", dataset: { action: "edit" } }, ico("edit")),
    h("button", { type: "button", title: "Sposta in un'altra cartella", "aria-label": "Sposta", dataset: { action: "move" } }, ico("folder")),
    h("button", { type: "button", class: "primary", title: "Connetti (doppio click)", dataset: { action: "connect" } }, "Connetti")));
}

// ---------------------------------------------------------------- azioni albero

function setCollapsed(id, collapsed) {
  if (collapsed) state.collapsed.add(id); else state.collapsed.delete(id);
  saveCollapsed();
  renderTree();
}

async function selectServer(id, mode = "detail") {
  if (!(await leaveEdit())) return;
  state.selected = id;
  if (mode === "edit") startEdit(id); else state.mode = "detail";
  markSelection();
  renderSide();
}

/** Aggiorna l'evidenziazione senza ricreare le righe (ricrearle romperebbe il doppio click). */
function markSelection() {
  for (const r of tree.querySelectorAll(".row.server")) {
    const on = r.dataset.id === state.selected;
    r.classList.toggle("selected", on);
    r.setAttribute("aria-selected", String(on));
    if (on) r.tabIndex = 0;
  }
}

async function newFolder(parentId) {
  const name = await ask({ message: "Nome della nuova cartella:", input: "", okLabel: "Crea" });
  if (!name) return;
  await mutate("POST", "/api/folders", { parentId, name }, () => {
    if (parentId) expandFolder(parentId);
  });
}

async function renameFolder(id) {
  const f = folderIndex.get(id).folder;
  const name = await ask({ message: "Nuovo nome della cartella:", input: f.name, okLabel: "Rinomina" });
  if (!name || name === f.name) return;
  await mutate("PUT", "/api/folders/" + encodeURIComponent(id), { name });
}

async function deleteFolder(id) {
  const f = folderIndex.get(id).folder;
  const path = "/api/folders/" + encodeURIComponent(id);
  try {
    try {
      if (!(await ask({ message: `Eliminare la cartella "${f.name}"?`, okLabel: "Elimina", danger: true }))) return;
      await api("DELETE", path);
    } catch (e) {
      if (e.status !== 409 || !e.data.servers && !e.data.folders) throw e;
      const parts = [];
      if (e.data.servers) parts.push(`${e.data.servers} server`);
      if (e.data.folders) parts.push(`${e.data.folders} sottocartelle`);
      const ok = await ask({
        message: `La cartella "${f.name}" contiene ${parts.join(" e ")}. Eliminare tutto? L'operazione non si può annullare (resta solo servers.yaml.bak).`,
        okLabel: "Elimina tutto", danger: true,
      });
      if (!ok) return;
      await api("DELETE", path + "?force=true");
    }
    await loadTree();
    toast("Cartella eliminata");
  } catch (e) { showError(e); }
}

async function deleteServer(id) {
  const s = serverIndex.get(id).server;
  if (!(await ask({ message: `Eliminare il server "${s.name}"?`, okLabel: "Elimina", danger: true }))) return;
  const ok = await mutate("DELETE", serverURL(id), undefined, () => {
    if (state.selected === id) { state.selected = null; state.mode = "none"; state.edit = null; }
  });
  if (ok) toast("Server eliminato");
}

async function duplicateServer(id) {
  try {
    const dup = await api("POST", serverURL(id, "/duplicate"));
    state.edit = null;
    await loadTree();
    state.selected = dup.id;
    startEdit(dup.id);
    render();
    toast("Copia creata");
  } catch (e) { showError(e); }
}

// ---------------------------------------------------------------- eventi albero

const tree = $("#tree");

tree.addEventListener("click", async (e) => {
  const row = e.target.closest(".row");
  if (!row) return;
  const { kind, id } = row.dataset;
  const btn = e.target.closest("[data-action]");
  const action = btn && btn.dataset.action;
  row.focus();
  if (kind === "folder") {
    switch (action) {
      case "new-server": return newServer(id);
      case "new-folder": return newFolder(id);
      case "rename": return renameFolder(id);
      case "delete-folder": return deleteFolder(id);
      default: return setCollapsed(id, !state.collapsed.has(id));
    }
  }
  switch (action) {
    case "link": return; // l'apertura la gestisce il browser (href)
    case "tag": return toggleTag(btn.dataset.tag);
    case "edit": return selectServer(id, "edit");
    case "move": return moveServerDialog(id);
    case "connect": return connect(id);
    default: {
      // Doppio click rilevato a mano: due click sullo stesso server entro 450 ms
      // connettono con la configurazione salvata, anche se nel frattempo il
      // pannello laterale è cambiato.
      const now = Date.now();
      if (lastClick.id === id && now - lastClick.t < 450) {
        lastClick = { id: null, t: 0 };
        return connect(id);
      }
      lastClick = { id, t: now };
      if (state.selected === id && state.mode === "detail") return; // già selezionato
      return selectServer(id);
    }
  }
});

let lastClick = { id: null, t: 0 };

// Evita la selezione del testo con il doppio click sulle righe.
tree.addEventListener("mousedown", (e) => {
  if (e.detail > 1 && e.target.closest(".row")) e.preventDefault();
});

tree.addEventListener("keydown", (e) => {
  const row = e.target.closest(".row");
  if (!row || e.target !== row) return;
  const rows = [...tree.querySelectorAll(".row")];
  const i = rows.indexOf(row);
  const { kind, id } = row.dataset;
  const focusRow = (r) => {
    if (!r) return;
    rows.forEach((x) => { x.tabIndex = -1; });
    r.tabIndex = 0;
    r.focus();
  };
  const open = row.getAttribute("aria-expanded") === "true";
  switch (e.key) {
    case "ArrowDown": focusRow(rows[i + 1]); break;
    case "ArrowUp": focusRow(rows[i - 1]); break;
    case "Home": focusRow(rows[0]); break;
    case "End": focusRow(rows[rows.length - 1]); break;
    case "ArrowRight":
      if (kind === "folder" && !open) setCollapsed(id, false);
      else if (kind === "folder") focusRow(rows[i + 1]);
      break;
    case "ArrowLeft": {
      if (kind === "folder" && open && !filtering()) { setCollapsed(id, true); break; }
      const parent = kind === "folder" ? folderIndex.get(id).parent : serverIndex.get(id).folder;
      if (parent && parent.id) focusRow(rows.find((r) => r.dataset.kind === "folder" && r.dataset.id === parent.id));
      break;
    }
    case "Enter":
      if (kind === "folder") setCollapsed(id, open);
      else if (e.ctrlKey) connect(id);
      else selectServer(id);
      break;
    case "F2":
      if (kind === "folder") renameFolder(id); else selectServer(id, "edit");
      break;
    case "Delete":
      if (kind === "folder") deleteFolder(id); else deleteServer(id);
      break;
    default: return;
  }
  e.preventDefault();
});

// ---------------------------------------------------------------- drag & drop

let drag = null; // { kind, id }

function clearDropMarks() {
  for (const el of document.querySelectorAll(".drop-before,.drop-after,.drop-into")) {
    el.classList.remove("drop-before", "drop-after", "drop-into");
  }
}

/** Calcola dove finirebbe l'elemento trascinato su questa riga. */
function dropPosition(row, e) {
  const { kind, id } = row.dataset;
  if (!drag || (drag.kind === kind && drag.id === id)) return null;
  const rect = row.getBoundingClientRect();
  const ratio = (e.clientY - rect.top) / rect.height;
  if (kind === "folder") {
    if (drag.kind === "folder") {
      if (isInside(id, drag.id)) return null; // dentro se stessa o una discendente
      if (ratio < 0.25) return "before";
      if (ratio > 0.75) return "after";
    }
    return "into";
  }
  // Riga server.
  if (drag.kind === "server") return ratio < 0.5 ? "before" : "after";
  return "into-parent"; // cartella su un server: va nella cartella del server
}

/** Posizione nella lista di destinazione, calcolata dopo aver tolto l'elemento trascinato. */
function indexAfterRemoval(list, draggedId, targetId, after) {
  const rest = list.filter((x) => x.id !== draggedId);
  const i = rest.findIndex((x) => x.id === targetId);
  return after ? i + 1 : i;
}

async function performMove(row, pos) {
  const { kind, id } = row.dataset;
  let folderId, index;
  if (kind === "folder") {
    if (pos === "into") {
      folderId = id;
      expandFolder(id);
    } else {
      const parent = folderIndex.get(id).parent;
      folderId = parent.id;
      index = indexAfterRemoval(parent.folders, drag.id, id, pos === "after");
    }
  } else {
    const folder = serverIndex.get(id).folder;
    folderId = folder.id;
    if (pos !== "into-parent") index = indexAfterRemoval(folder.servers, drag.id, id, pos === "after");
  }
  await moveDragged(folderId, index);
}

/**
 * "Sposta…": dialogo con l'albero delle cartelle; il server finisce in fondo
 * alla cartella scelta. Frecce/Tab per muoversi, Invio per confermare.
 */
function moveServerDialog(id) {
  const entry = serverIndex.get(id);
  if (!entry) return;
  const current = entry.folder.id || "";
  const dlg = h("dialog", { class: "dlg move" });
  const pick = async (folderId) => {
    dlg.close();
    const ok = await mutate("POST", serverURL(id, "/move"), { folderId }, () => {
      if (folderId) expandFolder(folderId);
    });
    if (ok) toast(`${entry.server.name} spostato in ${folderPath(folderIndex.get(folderId)?.folder || state.cfg.root)} ✓`);
  };
  const item = (f, depth) => {
    const here = (f.id || "") === current;
    return h("button", {
      type: "button", class: "move-item" + (here ? " current" : ""), style: `--depth:${depth}`, disabled: here,
      title: here ? "È già in questa cartella" : "Sposta qui", onclick: () => pick(f.id || ""),
    }, ico(f.id ? "folder" : "folder-open"), h("span", null, f.id ? f.name : "(radice)"), here && h("span", { class: "muted small" }, " · attuale"));
  };
  const items = [];
  const walkFolders = (f, depth) => {
    items.push(item(f, depth));
    for (const sub of f.folders) walkFolders(sub, depth + 1);
  };
  walkFolders(state.cfg.root, 0);
  const list = h("div", { class: "move-list" }, items);
  list.addEventListener("keydown", (e) => {
    if (e.key !== "ArrowDown" && e.key !== "ArrowUp") return;
    e.preventDefault();
    moveFocus([...list.querySelectorAll("button:not([disabled])")], e.key === "ArrowDown" ? 1 : -1);
  });
  dlg.append(h("form", { method: "dialog" },
    h("h3", null, "Sposta " + entry.server.name),
    h("div", { class: "muted small" }, "Ora in: ", folderPath(entry.folder)),
    list,
    h("div", { class: "dlg-buttons" }, h("button", { value: "cancel" }, "Annulla"))));
  dlg.addEventListener("close", () => dlg.remove());
  document.body.append(dlg);
  dlg.showModal();
  list.querySelector("button:not([disabled])")?.focus();
}

async function moveDragged(folderId, index) {
  const { kind, id } = drag;
  // La riga trascinata sparirà col nuovo render e potrebbe non emettere "dragend".
  endDrag();
  const path = kind === "server" ? "/api/servers/" : "/api/folders/";
  const body = { folderId };
  if (index !== undefined) body.index = index;
  await mutate("POST", path + encodeURIComponent(id) + "/move", body);
}

tree.addEventListener("dragstart", (e) => {
  const row = e.target.closest(".row");
  if (!row) return;
  drag = { kind: row.dataset.kind, id: row.dataset.id };
  e.dataTransfer.effectAllowed = "move";
  e.dataTransfer.setData("text/plain", row.dataset.id);
  row.classList.add("dragging");
  document.body.classList.add("is-dragging");
});

tree.addEventListener("dragover", (e) => {
  const row = e.target.closest(".row");
  if (!row || !drag) return;
  const pos = dropPosition(row, e);
  clearDropMarks();
  if (!pos) return;
  e.preventDefault();
  e.dataTransfer.dropEffect = "move";
  row.classList.add(pos === "before" ? "drop-before" : pos === "after" ? "drop-after" : "drop-into");
});

tree.addEventListener("drop", async (e) => {
  const row = e.target.closest(".row");
  if (!row || !drag) return;
  const pos = dropPosition(row, e);
  clearDropMarks();
  if (!pos) return;
  e.preventDefault();
  await performMove(row, pos);
});

const rootDrop = $("#root-drop");
rootDrop.addEventListener("dragover", (e) => {
  if (!drag) return;
  e.preventDefault();
  clearDropMarks();
  rootDrop.classList.add("drop-into");
});
rootDrop.addEventListener("dragleave", () => rootDrop.classList.remove("drop-into"));
rootDrop.addEventListener("drop", async (e) => {
  if (!drag) return;
  e.preventDefault();
  clearDropMarks();
  await moveDragged("", undefined);
});

function endDrag() {
  drag = null;
  clearDropMarks();
  document.body.classList.remove("is-dragging");
  for (const el of document.querySelectorAll(".dragging")) el.classList.remove("dragging");
}
document.addEventListener("dragend", endDrag);
