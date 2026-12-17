"use strict";

/* NetRunner – frontend: ricerca, scorciatoie e pulsanti della barra.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- ricerca e scorciatoie

const search = $("#search");
search.addEventListener("input", () => {
  state.query = search.value;
  renderTree();
});
search.addEventListener("keydown", (e) => {
  if (e.key === "ArrowDown" || e.key === "Enter") {
    const first = tree.querySelector(".row.server") || tree.querySelector(".row");
    if (first) { e.preventDefault(); first.tabIndex = 0; first.focus(); }
  } else if (e.key === "Escape") {
    if (search.value) { e.preventDefault(); search.value = ""; state.query = ""; renderTree(); } else search.blur();
  }
});

function focusSearch() {
  search.focus();
  search.select();
}

document.addEventListener("keydown", (e) => {
  if (document.querySelector("dialog[open]")) return;
  const typing = e.target.closest?.("input, textarea, select, [contenteditable]");
  if ((e.key === "k" || e.key === "K") && (e.ctrlKey || e.metaKey)) {
    e.preventDefault();
    focusSearch();
    return;
  }
  if (e.altKey && !e.ctrlKey && ["+", "=", "-", "0"].includes(e.key)) {
    e.preventDefault();
    if (e.key === "0") { setScale("font", 1); toast("Testo: 100%", "info"); }
    else stepScale("font", e.key === "-" ? -1 : 1);
    return;
  }
  if (e.altKey && !e.ctrlKey && (e.key === "t" || e.key === "T")) {
    e.preventDefault();
    cycleTheme();
    return;
  }
  if (e.key === "/" && !typing) {
    e.preventDefault();
    focusSearch();
    return;
  }
  // Digitare un carattere qualsiasi fuori dai campi di testo avvia la ricerca.
  if (!typing && e.key.length === 1 && e.key !== " " && !e.ctrlKey && !e.metaKey && !e.altKey) {
    e.preventDefault();
    search.focus();
    search.value += e.key;
    state.query = search.value;
    renderTree();
    return;
  }
  if (e.key === "Escape" && !e.target.closest("#search")) {
    if (state.mode === "keys" || state.mode === "net") {
      leaveEdit().then(() => renderSide());
    } else if (state.mode === "settings") {
      leaveEdit().then((ok) => { if (ok) renderSide(); });
    } else if (state.mode === "edit") {
      leaveEdit().then((ok) => { if (ok) cancelEdit(); });
    } else if (state.mode === "detail" && !typing) {
      state.mode = "none";
      state.selected = null;
      renderTree();
      renderSide();
    }
  }
});

/**
 * Home: chiude il pannello laterale (chiedendo conferma se ci sono modifiche
 * non salvate), azzera ricerca, filtri e selezione. Le cartelle restano
 * aperte o chiuse come le aveva lasciate l'utente.
 */
async function goHome() {
  closeConnectMenu();
  if (!(await leaveEdit())) return;
  state.selected = null;
  state.edit = null;
  state.mode = "none";
  state.query = "";
  search.value = "";
  state.tags.clear();
  render();
  $("#tree").scrollTop = 0;
}

$("#brand").addEventListener("click", (e) => { e.preventDefault(); goHome(); });
$("#btn-new-folder").addEventListener("click", () => newFolder(""));
$("#btn-new-server").addEventListener("click", () => newServer(folderForNew()));
$("#btn-settings").addEventListener("click", openSettings);
loadThemes();
$("#btn-ping").addEventListener("click", pingAll);
$("#btn-keys").addEventListener("click", openKeys);

window.addEventListener("beforeunload", (e) => {
  if (isDirty() || settingsDirty()) { e.preventDefault(); e.returnValue = ""; }
});
