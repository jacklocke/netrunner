"use strict";

/* NetRunner – frontend: impostazioni e launcher.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- impostazioni

/** "Ricarica" nelle impostazioni: rilegge il file e ridisegna il modulo con i dati nuovi. */
async function reloadFromSettings() {
  if (settingsDirty() && !(await ask({ message: "Le impostazioni non sono state salvate. Rileggere il file scartando le modifiche?", okLabel: "Rileggi", danger: true }))) return;
  state.settings = null;
  state.mode = "none";
  await reloadFromDisk();
  openSettings();
}

async function revealDataFile() {
  try { await api("POST", "/api/datafile/reveal"); }
  catch (e) { showError(e); }
}

const OS_LABELS = { "": "Tutti", windows: "Windows", linux: "Linux", darwin: "macOS" };

function settingsSnapshot(st) {
  return JSON.stringify([st.settings, st.launchers]);
}

function settingsDirty() {
  return state.mode === "settings" && state.settings && settingsSnapshot(state.settings) !== state.settings.original;
}

async function openSettings() {
  if (state.mode === "settings") return;
  if (!(await leaveEdit())) return;
  const st = {
    settings: structuredClone(state.cfg.settings),
    launchers: structuredClone(state.cfg.launchers),
  };
  st.original = settingsSnapshot(st);
  state.settings = st;
  state.mode = "settings";
  renderTree();
  renderSettings();
}

function closeSettings() {
  leaveEdit().then((ok) => { if (ok) renderSide(); });
}

function renderSettings() {
  const st = state.settings;
  const side = $("#side");

  const defSelect = (proto) => {
    const sel = h("select", { id: "set-def-" + proto });
    const fill = () => {
      const cur = st.settings.defaultLauncher[proto] || "";
      sel.replaceChildren(h("option", { value: "" }, "(nessuno)"),
        ...st.launchers.filter((l) => l.protocol === proto && l.id)
          .map((l) => h("option", { value: l.id, selected: l.id === cur }, l.name || l.id)));
      sel.value = st.launchers.some((l) => l.id === cur && l.protocol === proto) ? cur : "";
    };
    sel.addEventListener("change", () => { st.settings.defaultLauncher[proto] = sel.value; });
    fill();
    sel.refill = fill;
    return sel;
  };
  const defSelects = PROTOCOLS.map((p) => ({ p, sel: defSelect(p.id) }));
  const refreshDefaults = () => { for (const d of defSelects) d.sel.refill(); };

  const interval = h("input", { id: "set-interval", type: "number", min: "5", max: "3600", value: String(st.settings.pingIntervalSeconds), disabled: !!st.settings.pingDisabled });
  interval.addEventListener("input", () => { st.settings.pingIntervalSeconds = Number(interval.value) || 0; });
  const pingOn = h("input", { id: "set-ping", type: "checkbox", checked: !st.settings.pingDisabled });
  pingOn.addEventListener("change", () => { st.settings.pingDisabled = !pingOn.checked; interval.disabled = !pingOn.checked; });

  const list = h("div", { class: "launchers" });
  const renderList = () => {
    list.replaceChildren(...st.launchers.map((l, i) => launcherCard(l, i, () => { renderList(); refreshDefaults(); }, refreshDefaults)));
  };
  renderList();

  const form = h("form", { class: "edit settings", novalidate: true },
    h("h2", null, "Impostazioni"),
    h("div", { class: "datafile-box" },
      h("div", { class: "muted small" }, "File dati — è il file da portare su un altro PC:"),
      h("div", { class: "cmd-row" }, h("code", null, state.path), copyBtn(state.path, "Copia percorso")),
      h("div", { class: "buttons" },
        h("button", { type: "button", title: "Rileggi servers.yaml dal disco (dopo una modifica a mano)", onclick: reloadFromSettings }, ico("reload"), "Ricarica"),
        h("button", { type: "button", title: "Apri la cartella che contiene il file", onclick: revealDataFile }, ico("folder-open"), "Apri"))),
    h("div", { class: "form-error err" }),
    h("div", { class: "grid2" },
      defSelects.map(({ p, sel }) => formField("defaultLauncher." + p.id, "Launcher predefinito " + p.label, sel))),
    h("div", { class: "field check" }, h("label", null, pingOn, " Ping dei server attivo"),
      h("div", { class: "hint muted" }, "Spento, NetRunner non invia alcun ping (nemmeno con \"Aggiorna ora\"): i pallini restano grigi. Il ping degli Strumenti di rete funziona comunque.")),
    formField("pingIntervalSeconds", "Intervallo del ping (secondi)", interval),
    appearanceSection(),
    h("h3", null, "Launcher"),
    h("div", { class: "hint muted" },
      "Un argomento per riga. Segnaposto: {host} {port} {user} {target} (=user@host o host) {keyPath} {ppkPath}; ",
      "{path} è il percorso web (può restare vuoto senza eliminare l'argomento), {baud} la velocità della seriale, per cui {host} è la porta (COM3); ",
      "{dir} è la cartella del terminale locale, con ~ e %VARIABILI% espansi; ",
      "{keyArg} e {puttyKeyArg} diventano \"-i <chiave>\" e vanno su una riga da soli. ",
      "Un argomento con un segnaposto vuoto viene eliminato. Nell'eseguibile puoi usare ~ e %VARIABILI%."),
    list,
    h("button", { type: "button", onclick: () => {
      st.launchers.push({ id: "", name: "", protocol: "ssh", os: state.goos, exe: "", args: [] });
      renderList();
      list.lastElementChild.querySelector("input").focus();
    } }, "+ Aggiungi launcher"),
    " ",
    h("button", { type: "button", title: "Aggiunge i launcher predefiniti di NetRunner che non sono nell'elenco (es. Tabby)", onclick: async () => {
      try {
        const defs = await api("GET", "/api/launchers/defaults");
        const have = new Set(st.launchers.map((l) => l.id));
        const missing = defs.filter((d) => !have.has(d.id));
        if (!missing.length) { toast("Ci sono già tutti i launcher predefiniti", "info"); return; }
        st.launchers.push(...missing);
        for (const d of missing) if (!st.settings.defaultLauncher[d.protocol]) st.settings.defaultLauncher[d.protocol] = d.id;
        renderList();
        refreshDefaults();
        toast("Aggiunti: " + missing.map((d) => d.name).join(", ") + " — premi Salva", "info");
      } catch (e) { showError(e); }
    } }, "+ Aggiungi predefiniti mancanti"),
    h("div", { class: "buttons sticky" },
      h("button", { type: "submit", class: "primary" }, "Salva"),
      h("button", { type: "button", onclick: closeSettings }, "Chiudi")));

  form.addEventListener("submit", (e) => { e.preventDefault(); saveSettings(form); });
  st.form = form;
  side.replaceChildren(form);
}

/** Scheda di modifica di un launcher, con anteprima del comando. */
function launcherCard(l, index, onRemove, onIdentityChange) {
  const preview = h("code", { class: "preview" }, "…");
  let timer = 0;
  const status = h("div", { class: "small exe-status" });
  const updatePreview = () => {
    clearTimeout(timer);
    timer = setTimeout(async () => {
      try {
        const r = await api("POST", "/api/launchers/preview", l);
        preview.textContent = r.error ? "⚠ " + r.error : r.command;
        preview.classList.toggle("bad", !!r.error);
        const st = r.status;
        status.textContent = st.installed ? "✓ trovato: " + st.path : "✗ " + st.error;
        status.className = "small exe-status " + (st.installed ? "ok" : "bad");
      } catch (e) { preview.textContent = e.message; }
    }, 250);
  };

  const input = (key, attrs = {}) => {
    const el = h("input", { type: "text", value: l[key] || "", autocomplete: "off", spellcheck: "false", ...attrs });
    el.addEventListener("input", () => { l[key] = el.value.trim(); updatePreview(); if (key === "id" || key === "name") onIdentityChange(); });
    return el;
  };
  const select = (key, options) => {
    const el = h("select", null, Object.entries(options).map(([v, label]) => h("option", { value: v, selected: (l[key] || "") === v }, label)));
    el.addEventListener("change", () => { l[key] = el.value; updatePreview(); onIdentityChange(); });
    return el;
  };
  const args = h("textarea", { rows: String(Math.max(3, l.args.length)), spellcheck: "false" }, l.args.join("\n"));
  args.addEventListener("input", () => {
    l.args = args.value.split("\n").map((a) => a.trim()).filter((a) => a !== "");
    updatePreview();
  });

  const f = (label, el, field) => formField(`launchers.${index}.${field}`, label, el);
  updatePreview();
  return h("div", { class: "launcher-card", dataset: { index: String(index) } },
    h("div", { class: "grid2" },
      f("Nome", input("name"), "name"),
      f("ID (usato nello YAML)", input("id", { placeholder: "es. my-putty" }), "id")),
    h("div", { class: "grid2" },
      f("Protocollo", select("protocol", Object.fromEntries(PROTOCOLS.map((p) => [p.id, p.label]))), "protocol"),
      f("Sistema", select("os", OS_LABELS), "os")),
    f("Eseguibile", input("exe", { placeholder: "es. putty.exe o C:\\Programmi\\...\\putty.exe" }), "exe"),
    status,
    f("Argomenti (uno per riga)", args, "args"),
    h("div", { class: "muted small" }, "Anteprima su un server di esempio:"),
    preview,
    h("div", { class: "buttons" },
      h("button", { type: "button", class: "danger", onclick: async () => {
        if (!(await ask({ message: `Eliminare il launcher "${l.name || l.id || "senza nome"}"? I server che lo usano torneranno al predefinito.`, okLabel: "Elimina", danger: true }))) return;
        state.settings.launchers.splice(index, 1);
        onRemove();
      } }, "Elimina launcher")));
}

async function saveSettings(form) {
  const st = state.settings;
  try {
    await api("PUT", "/api/settings", { settings: st.settings, launchers: st.launchers });
    state.settings = null;
    backToDetail();
    await loadTree();
    toast("Impostazioni salvate ✓");
  } catch (e) {
    const errs = fieldErrors(e);
    showFieldErrors(form, errs, e.message);
    // Errori su campi del launcher non presenti come field: li mostriamo sulla scheda.
    for (const key of Object.keys(errs)) {
      const m = key.match(/^launchers\.(\d+)\./);
      if (m && !form.querySelector(`[data-field="${CSS.escape(key)}"]`)) {
        const card = form.querySelector(`.launcher-card[data-index="${m[1]}"] .field .err`);
        if (card) card.textContent = errs[key];
      }
    }
  }
}
