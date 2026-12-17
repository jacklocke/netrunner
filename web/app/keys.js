"use strict";

/* NetRunner – frontend: pannello Chiavi SSH e installazione della chiave.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- chiavi SSH

let keysCache = null; // { dir, keys }

async function loadKeys() {
  keysCache = await api("GET", "/api/keys");
  return keysCache;
}

/** Menu a tendina delle chiavi in ~/.ssh; mantiene il valore corrente anche se il file non esiste. */
function keySelect(current) {
  const sel = h("select", { id: "f-key" });
  const fill = (keys) => {
    const opts = [h("option", { value: "" }, "(nessuna — chiave predefinita del client)")];
    if (current && !keys.some((k) => k.name === current)) {
      opts.push(h("option", { value: current }, current + " (non trovata in ~/.ssh)"));
    }
    for (const k of keys) {
      const label = k.name + " — " + (k.type || "tipo sconosciuto") + (k.format === "ppk" ? " (PuTTY)" : "") + (k.encrypted ? " 🔒" : "");
      opts.push(h("option", { value: k.name }, label));
    }
    sel.replaceChildren(...opts);
    sel.value = current || "";
  };
  fill([]);
  loadKeys().then((r) => {
    // Non perdere una scelta già fatta dall'utente mentre la lista si caricava.
    const chosen = sel.value;
    fill(r.keys);
    if (chosen) sel.value = chosen;
  }).catch(() => {});
  return sel;
}

async function openKeys() {
  if (state.mode === "keys") return;
  if (!(await leaveEdit())) return;
  state.mode = "keys";
  markSelection();
  renderKeys();
}

/** Server che usano la chiave indicata. */
function serversUsingKey(name) {
  return allServers().filter((s) => s.protocol === "ssh" && s.key === name);
}

async function revealKey(name, pub = false) {
  try { await api("POST", "/api/keys/" + encodeURIComponent(name) + "/reveal" + (pub ? "?pub=true" : "")); }
  catch (e) { showError(e); }
}

/** Ricava il file .pub mancante dalla chiave privata (chiede la passphrase se serve). */
async function regeneratePub(name, passphrase = "") {
  try {
    await api("POST", "/api/keys/" + encodeURIComponent(name) + "/pub", passphrase ? { passphrase } : undefined);
    toast(name + ".pub creato ✓");
    renderKeys();
  } catch (e) {
    const msg = fieldErrors(e).passphrase;
    if (msg) {
      const pass = await ask({ message: msg[0].toUpperCase() + msg.slice(1) + ".", input: "", password: true, okLabel: "Ricava la pubblica" });
      if (pass) return regeneratePub(name, pass);
      return;
    }
    showError(e);
  }
}

/** Riga "file" di una chiave: etichetta, percorso, azioni e spiegazione. */
function keyFileRow(icon, label, path, note, ...buttons) {
  return h("div", { class: "key-file" },
    h("div", { class: "key-file-head" }, h("span", { class: "key-file-label" }, icon, " ", label), h("span", { class: "muted small" }, note)),
    h("div", { class: "cmd-row" }, h("code", null, path), ...buttons));
}

function keyCard(k, inAgent, highlight) {
  const users = serversUsingKey(k.name);
  const btn = (label, onclick, extra = {}) => h("button", { type: "button", onclick, ...extra }, label);
  const canInstall = k.publicKey && k.format !== "ppk";
  return h("div", { class: "key-card" + (highlight ? " new" : ""), dataset: { key: k.name } },
    h("div", { class: "key-head" },
      h("strong", null, k.name),
      h("span", { class: "proto" }, k.type || "?"),
      k.format === "ppk" && h("span", { class: "proto" }, "PuTTY"),
      k.encrypted && h("span", { class: "proto", title: "Protetta da passphrase" }, "🔒 passphrase"),
      k.created && h("span", { class: "muted small key-date", title: "Creata il " + new Date(k.created).toLocaleString() },
        fmtDay(k.created))),
    k.fingerprint && h("div", { class: "cmd-row" }, h("span", { class: "muted small" }, "Impronta"), h("code", null, k.fingerprint), copyBtn(k.fingerprint, "Copia impronta")),
    keyFileRow("🔑", "Privata", k.path, "resta su questo PC · non darla a nessuno",
      copyBtn(k.path, "Copia percorso della privata"),
      btn("Apri cartella", () => revealKey(k.name), { title: "Mostra il file in Esplora file" })),
    k.hasPub
      ? keyFileRow("📤", "Pubblica", k.pubPath, "è questa che va sul server",
        copyBtn(k.pubPath, "Copia percorso della pubblica"),
        k.publicKey && btn("Copia contenuto", () => copyText(k.publicKey), { title: "Copia la riga da incollare in authorized_keys o nel pannello del provider" }))
      : h("div", { class: "key-file" },
        h("div", { class: "key-file-head" }, h("span", { class: "key-file-label" }, "📤 Pubblica"), h("span", { class: "bad small" }, "manca il file " + k.name + ".pub")),
        k.format !== "ppk" && h("div", { class: "buttons" }, btn("Rigenera .pub dalla privata", () => regeneratePub(k.name)))),
    h("div", { class: "muted small" }, users.length ? "Usata da: " + users.map((s) => s.name).join(", ") : "Non associata a nessun server"),
    h("div", { class: "buttons" },
      canInstall && h("button", { type: "button", class: "primary", onclick: () => installKeyDialog({ keyName: k.name }) }, ico("key"), "Installa su un server…"),
      k.format !== "ppk" && (inAgent.has(k.fingerprint)
        ? h("span", { class: "ok small" }, "✓ in ssh-agent")
        : btn("Carica in ssh-agent", async () => { if (await loadKeyIntoAgent(k.name)) renderKeys(); }))));
}

/** Spiegazione in tre passi; aperta o chiusa come l'ha lasciata l'utente. */
function keysHelp() {
  const d = h("details", { class: "keys-help", open: localStorage.getItem("nr.keysHelp") !== "closed" },
    h("summary", null, "Come funzionano le chiavi SSH"),
    h("ol", null,
      h("li", null, h("strong", null, "Una chiave è una coppia di file. "),
        "La ", h("strong", null, "privata"), " (es. id_ed25519) resta su questo PC e non va mai copiata altrove; la ",
        h("strong", null, "pubblica"), " (id_ed25519.pub) si può dare a chiunque."),
      h("li", null, h("strong", null, "La pubblica va sul server, "),
        "aggiunta al file ~/.ssh/authorized_keys dell'utente con cui ti colleghi: usa «Installa su un server…» (con la password, oppure con un comando da incollare o dal pannello del provider)."),
      h("li", null, h("strong", null, "Associa la chiave al server "),
        "(campo Chiave nella modifica del server; l'installazione automatica lo fa da sola) e usa «Prova accesso con chiave» per verificare che non serva più la password.")));
  d.addEventListener("toggle", () => localStorage.setItem("nr.keysHelp", d.open ? "open" : "closed"));
  return d;
}

async function renderKeys(created = "") {
  const side = $("#side");
  if (!side.querySelector(".keys")) side.replaceChildren(h("div", { class: "muted" }, "Caricamento chiavi…"));
  let data, agent;
  try {
    [data, agent] = await Promise.all([loadKeys(), api("GET", "/api/agent").catch(() => null)]);
  } catch (e) { side.replaceChildren(h("div", { class: "err" }, e.message)); return; }
  if (state.mode !== "keys") return;
  const inAgent = new Set((agent?.keys || []).map((k) => k.fingerprint));
  const agentBox = h("div", { class: "agent-box" },
    h("div", null, h("strong", null, "ssh-agent: "),
      agent?.running
        ? h("span", { class: "ok" }, `attivo · ${agent.keys.length} ${agent.keys.length === 1 ? "chiave caricata" : "chiavi caricate"}`)
        : h("span", { class: "bad" }, "non attivo"),
      agent?.running && agent.startType && agent.startType !== "automatic" && h("span", { class: "muted small" }, " (avvio " + (agent.startType === "manual" ? "manuale" : "disabilitato") + ")")),
    h("div", { class: "muted small" }, "Serve ai client che non ricevono la chiave da riga di comando (es. Tabby): NetRunner ci carica la chiave del server prima di connettersi."),
    agent?.canEnable && h("div", { class: "buttons" },
      h("button", { type: "button", onclick: async () => { if (await enableAgent()) renderKeys(); } },
        agent.running ? "Imposta avvio automatico" : "Attiva ssh-agent")),
    !agent?.canEnable && !agent?.running && agent?.hint && h("div", { class: "muted small" }, agent.hint));

  const list = data.keys.length
    ? data.keys.map((k) => keyCard(k, inAgent, k.name === created))
    : [h("div", { class: "muted" }, "Nessuna chiave trovata: creane una qui sotto.")];

  const existing = new Set(data.keys.map((k) => k.name));
  let defName = "id_ed25519";
  for (let i = 2; existing.has(defName) || existing.has(defName + ".pub"); i++) defName = "id_ed25519_" + i;

  const name = h("input", { id: "k-name", type: "text", value: defName, autocomplete: "off", spellcheck: "false" });
  const comment = h("input", { id: "k-comment", type: "text", autocomplete: "off", placeholder: "es. mario@portatile" });
  const pass1 = h("input", { id: "k-pass1", type: "password", autocomplete: "new-password" });
  const pass2 = h("input", { id: "k-pass2", type: "password", autocomplete: "new-password" });
  const f = formField;

  const form = h("form", { class: "edit", novalidate: true },
    h("h3", null, "Crea chiave ed25519"),
    h("div", { class: "form-error err" }),
    f("name", "Nome file", name, "Verranno creati " + data.dir + (state.goos === "windows" ? "\\" : "/") + "<nome> (privata) e <nome>.pub (pubblica). I file esistenti non vengono mai sovrascritti."),
    f("comment", "Commento", comment, "Finisce nella chiave pubblica: aiuta a riconoscerla sul server."),
    f("passphrase", "Passphrase (facoltativa)", pass1, "Protegge la privata se qualcuno copia il file. Con ssh-agent la inserisci una volta sola."),
    f("passphrase2", "Ripeti passphrase", pass2),
    h("div", { class: "buttons" }, h("button", { type: "submit", class: "primary" }, "Crea chiave")));

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (pass1.value !== pass2.value) { showFieldErrors(form, { passphrase2: "Le passphrase non coincidono" }); return; }
    try {
      const k = await api("POST", "/api/keys", { name: name.value.trim(), comment: comment.value.trim(), passphrase: pass1.value });
      pass1.value = pass2.value = "";
      await renderKeys(k.name);
    } catch (err) {
      showFieldErrors(form, fieldErrors(err), err.message);
    }
  });

  // Dopo la creazione: il passo successivo in evidenza.
  const next = created && h("div", { class: "next-step" },
    h("div", null, h("strong", null, "Chiave " + created + " creata ✓"), " — ora la pubblica va messa sul server."),
    h("div", { class: "buttons" },
      h("button", { type: "button", class: "primary", onclick: () => installKeyDialog({ keyName: created }) }, ico("key"), "Installa su un server…"),
      h("button", { type: "button", onclick: () => renderKeys() }, "Più tardi")));

  side.replaceChildren(h("div", { class: "keys" },
    h("h2", null, "Chiavi SSH"),
    keysHelp(),
    h("div", { class: "cmd-row" }, h("span", { class: "muted small" }, "Cartella"), h("code", null, data.dir), copyBtn(data.dir, "Copia percorso")),
    next,
    agentBox,
    h("div", { class: "key-list" }, list),
    form,
    h("div", { class: "buttons" }, h("button", { type: "button", onclick: () => { backToDetail(); renderSide(); } }, "Chiudi"))));
  if (created) side.querySelector(".next-step")?.scrollIntoView({ block: "nearest" });
}

// Comandi per aggiungere la chiave pubblica sul server "a mano". La chiave
// viene quotata per la shell remota: è testo, mai interpretato come comando.
const shQuote = (s) => "'" + s.replace(/'/g, "'\\''") + "'";
const psQuote = (s) => "'" + s.replace(/'/g, "''") + "'";

function manualCommands(pub) {
  const k = shQuote(pub);
  return [
    { label: "Linux / macOS / BSD (shell dell'utente sul server)",
      cmd: `umask 077; mkdir -p ~/.ssh && touch ~/.ssh/authorized_keys && chmod 700 ~/.ssh && chmod 600 ~/.ssh/authorized_keys && (grep -qxF ${k} ~/.ssh/authorized_keys || echo ${k} >> ~/.ssh/authorized_keys)` },
    { label: "Windows con OpenSSH Server — utente normale (PowerShell)",
      cmd: `$k = ${psQuote(pub)}; $d = "$HOME\\.ssh"; New-Item -ItemType Directory -Force $d | Out-Null; $f = "$d\\authorized_keys"; if (-not (Test-Path $f) -or -not (Select-String -Path $f -SimpleMatch $k -Quiet)) { Add-Content -Path $f -Value $k }` },
    { label: "Windows con OpenSSH Server — utente amministratore (PowerShell come amministratore)",
      cmd: `$k = ${psQuote(pub)}; $f = "$env:ProgramData\\ssh\\administrators_authorized_keys"; if (-not (Test-Path $f) -or -not (Select-String -Path $f -SimpleMatch $k -Quiet)) { Add-Content -Path $f -Value $k }; icacls.exe $f /inheritance:r /grant "Administrators:F" /grant "SYSTEM:F"` },
  ];
}

/** Associa la chiave al server (campo Chiave) senza aprire la modifica. */
async function associateKey(serverId, keyName) {
  const s = serverIndex.get(serverId)?.server;
  if (!s) return false;
  const ok = await mutate("PUT", serverURL(serverId), { ...s, key: keyName });
  if (ok) toast(`Chiave ${keyName} associata a ${s.name} ✓`);
  return ok;
}

/**
 * Finestra "Installa chiave su un server": scegli server e chiave, poi il modo:
 * automatico (password chiesta una volta, solo in memoria), comando da
 * incollare sul server, oppure chiave da incollare nel pannello del provider.
 */
async function installKeyDialog({ serverId = "", keyName = "" } = {}) {
  let keys;
  try { keys = (await loadKeys()).keys.filter((k) => k.format !== "ppk" && k.type); } catch (e) { showError(e); return; }
  const servers = allServers().filter((s) => s.protocol === "ssh");
  if (!servers.length) { await ask({ message: "Non ci sono server SSH: creane uno prima di installare la chiave." }); return; }
  if (!serverId) serverId = (state.selected && servers.some((s) => s.id === state.selected)) ? state.selected : servers[0].id;

  const srvSel = h("select", { id: "ik-server" }, servers.map((s) =>
    h("option", { value: s.id, selected: s.id === serverId }, s.name + " — " + (s.user ? s.user + "@" : "") + s.host + (s.port !== 22 ? ":" + s.port : ""))));
  const keySel = h("select", { id: "ik-key" }, keys.map((k) =>
    h("option", { value: k.name }, k.name + " — " + k.type + (k.encrypted ? " 🔒" : ""))));
  const server = () => servers.find((s) => s.id === srvSel.value);
  const key = () => keys.find((k) => k.name === keySel.value);
  const pickKey = () => {
    const want = keyName || server()?.key;
    if (want && keys.some((k) => k.name === want)) keySel.value = want;
  };
  pickKey();

  // --- modo automatico
  const password = h("input", { id: "ik-pass", type: "password", autocomplete: "off" });
  const passLabel = h("label", { for: "ik-pass" });
  const passphrase = h("input", { id: "ik-passphrase", type: "password", autocomplete: "off" });
  const passphraseField = h("div", { class: "field" }, h("label", { for: "ik-passphrase" }, "Passphrase della chiave (facoltativa, serve per verificare l'accesso)"), passphrase);
  const hostBox = h("div", { class: "hostkey", hidden: true });
  const errBox = h("div", { class: "err" });
  const okBtn = h("button", { type: "submit", class: "primary" }, "Installa");
  const userWarn = h("div", { class: "err" });
  let acceptHostKey = "";
  const auto = h("div", { class: "ik-pane", dataset: { pane: "auto" } },
    h("div", { class: "muted small" }, "NetRunner si collega con la password, aggiunge la pubblica ad authorized_keys (senza duplicarla), verifica l'accesso con la chiave e la associa al server."),
    userWarn,
    h("div", { class: "field" }, passLabel, password,
      h("div", { class: "hint muted" }, "Usata una sola volta per questa connessione: non viene salvata.")),
    passphraseField, hostBox, errBox);

  // --- comando da incollare
  const manual = h("div", { class: "ik-pane", dataset: { pane: "manual" }, hidden: true });
  // --- pannello del provider
  const provider = h("div", { class: "ik-pane", dataset: { pane: "provider" }, hidden: true });

  const fillManual = () => {
    const k = key();
    const s = server();
    if (!k || !k.publicKey) {
      manual.replaceChildren(h("div", { class: "err" }, "Questa chiave non ha la pubblica: rigenerala dal pannello Chiavi."));
      provider.replaceChildren(manual.firstChild.cloneNode(true));
      return;
    }
    const associateBtn = () => h("button", { type: "button", onclick: () => associateKey(s.id, k.name) }, "Associa " + k.name + " a " + s.name);
    manual.replaceChildren(
      h("div", { class: "muted small" }, `Collegati a ${s.host} come ${s.user || "l'utente giusto"} (console del provider, altra chiave, KVM…) ed esegui il comando adatto. Aggiunge la chiave solo se non c'è già.`),
      ...manualCommands(k.publicKey).map((c) => h("div", { class: "cmd" },
        h("div", { class: "muted small" }, c.label),
        h("div", { class: "cmd-row" }, h("code", { class: "wrap" }, c.cmd), copyBtn(c.cmd, "Copia comando")))),
      h("div", { class: "buttons" },
        associateBtn(),
        h("button", { type: "button", onclick: () => { dlg.close(); testKey(s.id); } }, "Prova accesso con chiave")));
    provider.replaceChildren(
      h("div", { class: "muted small" }, "Molti provider (Hetzner, DigitalOcean, AWS, Proxmox/cloud-init…) chiedono la chiave pubblica quando crei il server, o nel pannello «SSH keys». Incolla questa riga:"),
      h("div", { class: "cmd-row" }, h("code", { class: "wrap" }, k.publicKey), copyBtn(k.publicKey, "Copia chiave pubblica")),
      h("div", { class: "muted small" }, "File: " + (k.pubPath || k.path + ".pub")),
      h("div", { class: "buttons" },
        associateBtn()));
  };
  const sync = () => {
    const s = server();
    const k = key();
    passLabel.textContent = "Password di " + (s.user || "?") + " su " + s.host;
    userWarn.textContent = s.user ? "" : "Imposta l'utente del server prima di installare la chiave.";
    passphraseField.hidden = !(k && k.encrypted);
    acceptHostKey = "";
    hostBox.hidden = true;
    okBtn.textContent = "Installa";
    fillManual();
  };
  srvSel.addEventListener("change", () => { keyName = ""; pickKey(); sync(); });
  keySel.addEventListener("change", sync);

  const tabs = [["auto", "Automatica (password)"], ["manual", "Comando da incollare"], ["provider", "Pannello del provider"]];
  const tabBar = h("div", { class: "tabs", role: "tablist" }, tabs.map(([id, label], i) =>
    h("button", { type: "button", role: "tab", class: "tab" + (i === 0 ? " active" : ""), dataset: { tab: id },
      onclick: () => {
        for (const b of tabBar.children) b.classList.toggle("active", b.dataset.tab === id);
        for (const p of [auto, manual, provider]) p.hidden = p.dataset.pane !== id;
        okBtn.hidden = id !== "auto";
      } }, label)));

  const dlg = h("dialog", { class: "dlg install" });
  const close = () => { password.value = ""; passphrase.value = ""; dlg.close(); };
  const form = h("form", { novalidate: true },
    h("h3", null, "Installa chiave su un server"),
    keys.length === 0 && h("div", { class: "err" }, "Nessuna chiave OpenSSH in ~/.ssh: creane una dal pannello Chiavi."),
    h("div", { class: "grid2" },
      h("div", { class: "field" }, h("label", { for: "ik-server" }, "Server"), srvSel),
      h("div", { class: "field" }, h("label", { for: "ik-key" }, "Chiave"), keySel)),
    tabBar, auto, manual, provider,
    h("div", { class: "dlg-buttons" },
      h("button", { type: "button", onclick: close }, "Chiudi"),
      okBtn));
  sync();

  form.addEventListener("submit", async (e) => {
    e.preventDefault();
    if (okBtn.hidden) return;
    errBox.textContent = "";
    const s = server();
    if (!password.value) { errBox.textContent = "Inserisci la password"; password.focus(); return; }
    okBtn.disabled = true;
    okBtn.textContent = "Connessione…";
    try {
      const res = await api("POST", "/api/keys/install", {
        serverId: s.id, key: keySel.value, password: password.value,
        passphrase: passphrase.value, acceptHostKey,
      });
      close();
      const lines = [res.message];
      if (res.hostKeyAdded) lines.push("L'host è stato aggiunto a known_hosts.");
      if (res.associated) lines.push(`Chiave "${keySel.value}" associata a ${s.name}.`);
      await ask({ message: lines.join("\n"), okLabel: "OK" });
      await loadTree();
      if (state.mode === "keys") renderKeys();
    } catch (err) {
      if (err.data.code === "hostkey_unknown") {
        acceptHostKey = err.data.fingerprint;
        showHostKey(hostBox, err.data);
        okBtn.textContent = "Conferma e installa";
        okBtn.disabled = false;
        return;
      }
      errBox.textContent = err.message;
      if (err.data.code === "hostkey_changed") hostBox.hidden = true;
    }
    okBtn.disabled = false;
    okBtn.textContent = acceptHostKey ? "Conferma e installa" : "Installa";
  });

  dlg.append(form);
  dlg.addEventListener("close", () => { password.value = ""; passphrase.value = ""; dlg.remove(); });
  document.body.append(dlg);
  dlg.showModal();
  (server().user ? password : srvSel).focus();
}

/** Riquadro con il fingerprint di un host non ancora in known_hosts. */
function showHostKey(box, d) {
  box.hidden = false;
  box.replaceChildren(
    h("strong", null, "Prima connessione a " + d.host),
    h("div", null, "Verifica che il fingerprint della host key sia quello del server:"),
    h("code", null, d.fingerprint + "  (" + d.keyType + ")"),
    h("div", { class: "muted small" }, "Se corrisponde, conferma: verrà aggiunto a ~/.ssh/known_hosts."));
}

/** Prova l'accesso al server con la sua chiave, senza password. */
async function testKey(id, opts = {}) {
  const s = serverIndex.get(id)?.server;
  if (!s) return;
  toast("Provo l'accesso a " + s.name + "…", "info");
  try {
    const r = await api("POST", serverURL(id, "/test-key"), opts);
    await ask({ message: "✓ " + r.message + (r.hostKeyAdded ? "\nL'host è stato aggiunto a known_hosts." : ""), okLabel: "OK" });
  } catch (e) {
    const d = e.data;
    if (d.code === "hostkey_unknown") {
      const ok = await ask({ message: `Prima connessione a ${d.host}.\nVerifica che il fingerprint della host key sia quello del server:\n\n${d.fingerprint}  (${d.keyType})\n\nSe corrisponde, conferma: verrà aggiunto a ~/.ssh/known_hosts.`, okLabel: "Conferma" });
      if (ok) return testKey(id, { ...opts, acceptHostKey: d.fingerprint });
      return;
    }
    if (d.code === "key_passphrase") {
      const pass = await ask({ message: `La chiave ${s.key} è protetta da passphrase: inseriscila per provare l'accesso (non viene salvata).`, input: "", password: true, okLabel: "Prova" });
      if (pass) return testKey(id, { ...opts, passphrase: pass });
      return;
    }
    if (d.code === "auth_failed") {
      const again = await ask({ message: "✗ " + e.message + ".\n\nVuoi installare la chiave su questo server?", okLabel: "Installa chiave…" });
      if (again) installKeyDialog({ serverId: id, keyName: s.key });
      return;
    }
    await ask({ message: "✗ " + e.message, okLabel: "OK" });
  }
}
