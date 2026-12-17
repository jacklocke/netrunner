"use strict";

/* NetRunner – frontend: strumenti di rete.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- strumenti di rete

const NET_TABS = [
  ["scan", "Porte"], ["port", "Verifica porta"], ["dns", "DNS"], ["trace", "Percorso"], ["nmap", "Nmap"],
  ["tls", "Certificato TLS"], ["ping", "Ping continuo"], ["wol", "Wake-on-LAN"], ["subnet", "Subnet calculator"],
];

/** Chiamata API con risposta NDJSON: onEvent riceve un oggetto per riga, man mano che arriva. */
async function streamApi(path, body, onEvent, signal) {
  const res = await apiFetch("POST", path, body, signal);
  if (!res) return;
  const reader = res.body.getReader();
  const dec = new TextDecoder();
  let buf = "";
  try {
    for (;;) {
      const { value, done } = await reader.read();
      if (done) break;
      buf += dec.decode(value, { stream: true });
      let i;
      while ((i = buf.indexOf("\n")) >= 0) {
        const line = buf.slice(0, i).trim();
        buf = buf.slice(i + 1);
        if (line) onEvent(JSON.parse(line));
      }
    }
  } catch (e) {
    if (e.name !== "AbortError") throw e;
  }
}

/**
 * Esegue un'operazione in streaming del pannello di rete (scansione, percorso):
 * il pulsante diventa "Interrompi" e l'operazione si può annullare con
 * stopNet(). Gli errori finiscono in err. Restituisce true se è stata interrotta.
 */
async function netTask(n, btn, err, work) {
  const label = btn.textContent;
  const ac = new AbortController();
  n.abort = ac;
  btn.textContent = "Interrompi";
  try {
    await work(ac.signal);
  } catch (e) {
    err.textContent = e.message;
  } finally {
    if (n.abort === ac) n.abort = null;
    btn.textContent = label;
  }
  return ac.signal.aborted;
}

/** Ferma la scansione, il percorso o il ping continuo in corso. */
function stopNet() {
  const n = state.net;
  if (!n) return;
  if (n.abort) { n.abort.abort(); n.abort = null; }
  n.pinging = false;
  clearTimeout(n.pingTimer);
}

/** Apre il pannello degli strumenti di rete; la destinazione è il server selezionato, se c'è. */
async function openNet(opts = {}) {
  if (state.mode !== "net" && !(await leaveEdit())) return;
  stopNet();
  const sel = state.selected && serverIndex.has(state.selected) ? serverIndex.get(state.selected).server : null;
  const prev = state.net || {};
  state.mode = "net";
  state.net = {
    tab: opts.tab || localStorage.getItem("nr.netTab") || "scan",
    host: opts.host ?? (sel ? sel.host : prev.host || ""),
    serverId: opts.serverId ?? (sel ? sel.id : ""),
    preset: prev.preset, custom: prev.custom, dnsServer: prev.dnsServer || "",
  };
  if (!NET_TABS.some(([id]) => id === state.net.tab)) state.net.tab = "scan";
  document.body.classList.add("net-open");
  markSelection();
  renderNet();
}

function closeNet() {
  stopNet();
  document.body.classList.remove("net-open");
}

function renderNet() {
  if (state.mode !== "net") return;
  const n = state.net;
  const body = h("div", { class: "net-body" });
  const tabs = h("div", { class: "tabs", role: "tablist" }, NET_TABS.map(([id, label]) =>
    h("button", {
      type: "button", role: "tab", class: "tab" + (id === n.tab ? " active" : ""), "aria-selected": String(id === n.tab),
      onclick: () => { stopNet(); n.tab = id; localStorage.setItem("nr.netTab", id); renderNet(); },
    }, label)));
  $("#side").replaceChildren(h("div", { class: "net" },
    h("div", { class: "detail-head" },
      h("h2", null, "Strumenti di rete"),
      h("button", { type: "button", class: "icon", title: "Chiudi (Esc)", "aria-label": "Chiudi", onclick: () => leaveEdit().then(() => renderSide()) }, "✕")),
    tabs, body));
  NET_PANES[n.tab](body, n);
  const first = body.querySelector("input, select");
  if (first) first.focus();
}

/** Campo destinazione con i suggerimenti presi dai server salvati. */
function netHostInput(n, placeholder = "host o indirizzo IP") {
  const byHost = new Map();
  for (const { server } of serverIndex.values()) {
    if (!byHost.has(server.host)) byHost.set(server.host, server.name);
  }
  const input = h("input", {
    type: "text", class: "net-host", value: n.host, placeholder, spellcheck: "false", list: "net-hosts", "aria-label": "Destinazione",
    oninput: () => { n.host = input.value.trim(); },
  });
  const dl = h("datalist", { id: "net-hosts" }, [...byHost].map(([host, name]) => h("option", { value: host, label: name })));
  return { input, el: h("span", { class: "net-target" }, input, dl) };
}

function netForm(onsubmit, ...children) {
  return h("form", { class: "net-form", novalidate: true, autocomplete: "off", onsubmit: (e) => { e.preventDefault(); onsubmit(); } }, ...children);
}

/** Controllo comune della destinazione prima di partire. */
function needHost(n, target, err) {
  if (n.host) return true;
  err.textContent = "Indica l'host o l'indirizzo IP";
  target.input.focus();
  return false;
}

function fmtDay(iso) {
  return iso ? new Date(iso).toLocaleDateString() : "";
}

/** Campo porta del pannello di rete; il valore resta in n[key] tra un cambio di scheda e l'altro. */
function portInput(n, key, def) {
  const el = h("input", { type: "number", class: "net-port", min: "1", max: "65535", value: String(n[key] || def), "aria-label": "Porta" });
  el.addEventListener("input", () => { n[key] = Number(el.value); });
  return el;
}

function stateLabel(st) {
  return { open: "aperta", closed: "chiusa", filtered: "nessuna risposta" }[st] || st;
}

/** Riga della tabella dei risultati per una porta. */
function scanRow(p, n) {
  const details = [];
  if (p.product) details.push(h("div", null, p.product));
  if (p.detail) details.push(h("div", { class: "muted" }, p.detail));
  if (p.tls) details.push(h("div", { class: "muted" }, `${p.tls.version} · certificato ${p.tls.subject} (${p.tls.issuer || "?"}) · scade ${fmtDay(p.tls.notAfter)}`));
  if (p.pq) details.push(h("div", { class: "pq" }, "Post-quantum: " + p.pq));
  if (p.osHint) details.push(h("div", { class: "muted" }, "Sistema: " + p.osHint));
  const proto = { ssh: "ssh", "ssh-alt": "ssh", rdp: "rdp", telnet: "telnet", ftp: "ftp", http: "http", "http-alt": "http", "http-proxy": "http",
    https: "https", "https-alt": "https", vnc: "vnc", "vnc-1": "vnc" }[p.service] || "";
  const actions = [];
  if (proto) {
    actions.push(h("button", {
      type: "button", title: "Crea un server " + proto.toUpperCase() + " con questo host e questa porta",
      onclick: () => newServer(folderForNew(), { name: n.host, protocol: proto, host: n.host, port: p.port }),
    }, "+ Server"));
  }
  if (p.tls) {
    actions.push(h("button", { type: "button", title: "Analizza il certificato", onclick: () => { stopNet(); n.tab = "tls"; n.tlsPort = p.port; renderNet(); } }, "Certificato"));
  }
  return h("tr", { class: "st-" + p.state, dataset: { port: String(p.port) } },
    h("td", null, String(p.port), p.state !== "open" && h("div", { class: "muted small" }, stateLabel(p.state))),
    h("td", null, p.service || "?", p.ms ? h("div", { class: "muted small" }, fmtLatency(p.ms)) : null),
    h("td", null, details.length ? details : h("span", { class: "muted" }, "—")),
    h("td", { class: "net-actions" }, actions));
}

function insertByPort(tbody, row) {
  const port = Number(row.dataset.port);
  const after = [...tbody.children].find((r) => Number(r.dataset.port) > port);
  tbody.insertBefore(row, after || null);
}

function scanTable() {
  const tbody = h("tbody");
  const table = h("table", { class: "net-table", hidden: true },
    h("thead", null, h("tr", null, h("th", null, "Porta"), h("th", null, "Servizio"), h("th", null, "Software e dettagli"), h("th", null, ""))),
    tbody);
  return { table, tbody };
}

// N1: scansione delle porte
function scanPane(body, n) {
  const target = netHostInput(n);
  const preset = h("select", { "aria-label": "Porte da controllare" },
    h("option", { value: "common" }, "Porte comuni (~100)"),
    h("option", { value: "admin" }, "Accesso remoto e gestione"),
    h("option", { value: "custom" }, "Personalizzate…"));
  preset.value = n.preset || "common";
  const custom = h("input", { type: "text", class: "net-ports", value: n.custom || "", placeholder: "es. 22,80,443,8000-8100", spellcheck: "false", "aria-label": "Porte personalizzate" });
  const sync = () => { custom.hidden = preset.value !== "custom"; n.preset = preset.value; };
  preset.addEventListener("change", () => { sync(); if (!custom.hidden) custom.focus(); });
  custom.addEventListener("input", () => { n.custom = custom.value; });
  sync();
  const btn = h("button", { type: "submit", class: "primary" }, "Scansiona");
  const err = h("div", { class: "err" });
  const prog = h("progress", { max: "1", value: "0", hidden: true });
  const status = h("div", { class: "muted small" });
  const summary = h("ul", { class: "net-summary" });
  const { table, tbody } = scanTable();

  const run = async () => {
    err.textContent = "";
    summary.replaceChildren();
    tbody.replaceChildren();
    table.hidden = true;
    if (!needHost(n, target, err)) return;
    prog.hidden = false;
    prog.value = 0;
    status.textContent = "Risoluzione di " + n.host + "…";
    let ip = "";
    let found = 0;
    const aborted = await netTask(n, btn, err, (signal) =>
      streamApi("/api/net/scan", { host: n.host, ports: preset.value === "custom" ? custom.value : preset.value }, (ev) => {
        switch (ev.type) {
          case "start":
            ip = ev.ip;
            status.textContent = `Controllo di ${ev.total} porte su ${ip}…`;
            break;
          case "progress":
            prog.value = ev.done / ev.total;
            status.textContent = `${ev.done} di ${ev.total} porte controllate su ${ip} · ${found} aperte`;
            break;
          case "port":
            found++;
            table.hidden = false;
            insertByPort(tbody, scanRow(ev.port, n));
            break;
          case "done":
            status.textContent = `Completata in ${((ev.elapsedMs || 0) / 1000).toFixed(1)} s su ${ip}: ${ev.open} aperte, ${ev.closed} chiuse, ${ev.filtered} senza risposta.`;
            summary.replaceChildren(...(ev.summary || []).map((s) => h("li", null, s)));
            if (!ev.open) summary.append(h("li", null, "Nessuna porta aperta: l'host è spento, un firewall blocca tutto, oppure i servizi sono su porte diverse."));
            break;
          case "error":
            err.textContent = ev.error;
            break;
        }
      }, signal));
    if (aborted) status.textContent = "Scansione interrotta · " + found + " porte aperte trovate";
    prog.hidden = true;
  };

  body.append(
    netForm(() => (n.abort ? stopNet() : run()), target.el, preset, custom, btn),
    h("p", { class: "muted small" }, "Riconosce i servizi (SSH, web, RDP, posta, database…), il software e il sistema operativo quando lo dichiarano. ",
      h("strong", null, "Scansiona solo server tuoi o per cui hai l'autorizzazione:"), " sulle reti altrui può essere considerata un attacco."),
    err, prog, status, summary, table);
}

// N4: controllo di una porta
function portPane(body, n) {
  const target = netHostInput(n);
  const port = portInput(n, "checkPort", 443);
  const err = h("div", { class: "err" });
  const out = h("div", { class: "muted small" });
  const { table, tbody } = scanTable();
  const run = async () => {
    err.textContent = "";
    out.textContent = "";
    tbody.replaceChildren();
    table.hidden = true;
    if (!needHost(n, target, err)) return;
    out.textContent = "Connessione in corso…";
    try {
      await streamApi("/api/net/scan", { host: n.host, ports: String(port.value), all: true }, (ev) => {
        if (ev.type === "error") err.textContent = ev.error;
        if (ev.type !== "port") return;
        const p = ev.port;
        out.replaceChildren(h("strong", { class: "st-" + p.state }, {
          open: "Aperta", closed: "Chiusa: l'host risponde, ma nessun servizio ascolta su questa porta",
          filtered: "Nessuna risposta entro il timeout: un firewall scarta i pacchetti, oppure l'host è spento",
        }[p.state]), p.state === "open" ? " · connessione in " + fmtLatency(p.ms) : "");
        if (p.state === "open") { table.hidden = false; tbody.append(scanRow(p, n)); }
      });
    } catch (e) {
      out.textContent = "";
      err.textContent = e.message;
    }
  };
  body.append(netForm(run, target.el, port, h("button", { type: "submit", class: "primary" }, "Verifica")),
    h("p", { class: "muted small" }, "Verifica se una porta TCP è raggiungibile da questo PC, come «Test-NetConnection -Port» o «nc -z»."),
    err, out, table);
}

// N2: DNS
function dnsPane(body, n) {
  const target = netHostInput(n, "nome (es. example.com) o IP per la ricerca inversa");
  const server = h("input", { type: "text", class: "net-dns", value: n.dnsServer, placeholder: "DNS: sistema", spellcheck: "false", title: "Server DNS da interrogare (es. 1.1.1.1). Vuoto: quello del sistema", "aria-label": "Server DNS" });
  server.addEventListener("input", () => { n.dnsServer = server.value.trim(); });
  const err = h("div", { class: "err" });
  const out = h("div");
  const run = async () => {
    err.textContent = "";
    out.replaceChildren();
    if (!needHost(n, target, err)) return;
    out.append(h("div", { class: "muted small" }, "Ricerca in corso…"));
    try {
      const r = await api("POST", "/api/net/dns", { name: n.host, server: n.dnsServer });
      out.replaceChildren(
        h("div", { class: "muted small" }, `Server: ${r.server} · ${fmtLatency(r.ms)}`),
        r.records.length
          ? h("table", { class: "net-table" },
            h("thead", null, h("tr", null, h("th", null, "Tipo"), h("th", null, "Valore"), h("th", null, ""))),
            h("tbody", null, r.records.map((rec) => h("tr", null,
              h("td", null, rec.type), h("td", { class: "mono wrap" }, rec.value), h("td", null, copyBtn(rec.value))))))
          : h("p", null, "Nessun record trovato."),
        Object.entries(r.errors || {}).map(([t, e]) => h("div", { class: "err" }, t + ": " + e)));
    } catch (e) {
      out.replaceChildren();
      err.textContent = e.message;
    }
  };
  body.append(netForm(run, target.el, server, h("button", { type: "submit", class: "primary" }, "Cerca")),
    h("p", { class: "muted small" }, "Record A, AAAA, CNAME, MX, NS e TXT di un nome; con un indirizzo IP, il nome associato (PTR). Indica un server DNS per confrontare le risposte, es. quello interno e 1.1.1.1."),
    err, out);
}

/**
 * Parti comuni ai pannelli che mostrano l'output di un programma riga per riga
 * (percorso, nmap). params restituisce i campi della richiesta oltre a host;
 * toggle avvia o interrompe.
 */
function lineTask(n, target, path, params) {
  const btn = h("button", { type: "submit", class: "primary" }, "Avvia");
  const err = h("div", { class: "err" });
  const out = h("pre", { class: "net-out", hidden: true });
  const run = async () => {
    err.textContent = "";
    out.textContent = "";
    if (!needHost(n, target, err)) return;
    out.hidden = false;
    const aborted = await netTask(n, btn, err, (signal) =>
      streamApi(path, { host: n.host, ...params() }, (ev) => {
        if (ev.type === "line") {
          out.textContent += ev.text + "\n";
          out.scrollTop = out.scrollHeight;
        } else if (ev.type === "error") err.textContent = ev.error;
      }, signal));
    if (aborted) out.textContent += "(interrotto)\n";
  };
  return { btn, err, out, toggle: () => (n.abort ? stopNet() : run()) };
}

// N3: percorso (tracert / traceroute / mtr)
function tracePane(body, n) {
  const target = netHostInput(n);
  const resolve = h("input", { type: "checkbox", checked: !!n.traceResolve });
  resolve.addEventListener("change", () => { n.traceResolve = resolve.checked; });
  const { btn, err, out, toggle } = lineTask(n, target, "/api/net/trace", () => ({ resolve: resolve.checked }));
  body.append(netForm(toggle, target.el, h("label", { class: "small" }, resolve, " Nomi dei router"), btn),
    h("p", { class: "muted small" }, "Mostra i router attraversati per arrivare alla destinazione, con i tempi di risposta: utile per capire dove si ferma o rallenta la connessione. Usa tracert su Windows, mtr o traceroute su Linux e macOS. Può richiedere fino a un minuto; «*» indica un router che non risponde, ed è spesso normale."),
    err, out);
}

// N9: nmap con profili fissi. Gli stessi id e argomenti sono in
// internal/nettools/nmap.go: vanno cambiati insieme (TestNmapProfilesMatchUI).
// singleHost: argomenti in più quando la destinazione non è una rete.
const NMAP_PROFILES = [
  { id: "discovery", label: "Host discovery", args: "-sn -T4",
    desc: "Trova quali host sono accesi, senza controllare le porte. Pensato per una rete intera (es. 192.168.1.0/24): elenca gli indirizzi che rispondono, con nome e, in rete locale, MAC e produttore della scheda. Pochi secondi." },
  { id: "quick", label: "Quick recon", args: "-T4 -F -sV --version-light --open --stats-every 15s", singleHost: "-Pn",
    desc: "Le 100 porte TCP più comuni, con un riconoscimento leggero dei servizi e delle versioni. Mostra solo le porte aperte. Un primo sguardo veloce, di solito meno di un minuto." },
  { id: "deep", label: "Deep enumeration", args: "-T4 -p- -sV -sC --open -v --stats-every 30s", singleHost: "-Pn",
    desc: "Tutte le 65535 porte TCP, con versioni dei servizi e gli script NSE predefiniti (titoli web, certificati, metodi supportati, banner…). Trova anche i servizi su porte insolite. Può durare diversi minuti per host." },
  { id: "vuln", label: "Vulnerability scan", args: "-T4 -sV --script vuln --stats-every 30s", singleHost: "-Pn",
    desc: "Sulle 1000 porte TCP comuni riconosce i servizi e lancia gli script NSE della categoria «vuln», che cercano vulnerabilità note (CVE, configurazioni deboli). Alcuni script sono invasivi: usalo solo su sistemi che sei autorizzato a testare. Lento." },
  { id: "udp", label: "UDP scan", args: "-sU -T4 --top-ports 100 --max-retries 2 --open --stats-every 30s", singleHost: "-Pn",
    desc: "Le 100 porte UDP più comuni (DNS, SNMP, NTP, DHCP, TFTP, IPsec…), spesso dimenticate dai firewall. «open|filtered» significa nessuna risposta: normale in UDP. Richiede privilegi di amministratore/root ed è lento (alcuni minuti)." },
];

function nmapPane(body, n) {
  const target = netHostInput(n, "host, IP o rete (es. 192.168.1.0/24)");
  const profile = h("select", { "aria-label": "Profilo nmap" }, NMAP_PROFILES.map((p) => h("option", { value: p.id }, p.label)));
  profile.value = NMAP_PROFILES.some((p) => p.id === n.nmapProfile) ? n.nmapProfile : "quick";
  const desc = h("p", { class: "small" });
  const cmd = h("code", { class: "small" });
  const sync = () => {
    const p = NMAP_PROFILES.find((x) => x.id === profile.value);
    n.nmapProfile = p.id;
    desc.textContent = p.desc;
    const network = n.host.includes("/");
    cmd.textContent = ["nmap", p.args, !network && p.singleHost, n.host || "<destinazione>"].filter(Boolean).join(" ");
  };
  profile.addEventListener("change", sync);
  target.input.addEventListener("input", sync);
  sync();
  const { btn, err, out, toggle } = lineTask(n, target, "/api/net/nmap", () => ({ profile: profile.value }));
  body.append(netForm(toggle, target.el, profile, btn),
    desc, h("p", { class: "muted small" }, cmd),
    h("p", { class: "muted small" }, "Richiede nmap installato (su Windows da nmap.org, con Npcap). Scansiona solo sistemi tuoi o per cui hai l'autorizzazione."),
    err, out);
}

// N5: certificato TLS, con il livello post-quantum
function tlsPane(body, n) {
  const target = netHostInput(n);
  const port = portInput(n, "tlsPort", 443);
  const err = h("div", { class: "err" });
  const out = h("div");
  const run = async () => {
    err.textContent = "";
    out.replaceChildren();
    if (!needHost(n, target, err)) return;
    out.append(h("div", { class: "muted small" }, "Connessione in corso…"));
    try {
      out.replaceChildren(tlsReport(await api("POST", "/api/net/tls", { host: n.host, port: Number(port.value) || 443 })));
    } catch (e) {
      out.replaceChildren();
      err.textContent = e.message;
    }
  };
  body.append(netForm(run, target.el, port, h("button", { type: "submit", class: "primary" }, "Analizza")),
    h("p", { class: "muted small" }, "Catena dei certificati, scadenza, nomi coperti, versione TLS e protezione post-quantum. Funziona su qualsiasi servizio TLS: HTTPS, IMAPS, LDAPS, RDP no."),
    err, out);
}

function tlsReport(r) {
  const row = (label, value, copy = false) => drow(label, value, { copy, cls: "wrap" });
  const leaf = r.chain[0];
  return h("div", { class: "tls-report" },
    h("div", { class: "verdict " + (r.valid ? "good" : "bad") },
      r.valid ? "Certificato valido per " + r.host : "Certificato NON valido: " + r.verifyError),
    (r.warnings || []).map((w) => h("div", { class: "verdict warn" }, w)),
    h("h3", null, "Post-quantum"),
    h("ul", { class: "net-summary" }, r.pq.map((t, i) =>
      h("li", null, h("span", { class: "badge " + ((i === 0 ? r.kexPQ : r.certPQ) ? "good" : "plain") }, (i === 0 ? r.kexPQ : r.certPQ) ? "PQ" : "classico"), " ", t))),
    h("h3", null, "Connessione"),
    h("dl", { class: "dlist" },
      row("Indirizzo", r.ip + ":" + r.port),
      row("Versione", r.version),
      row("Cifratura", r.cipher),
      row("Scambio chiavi", r.keyExchange),
      row("ALPN", r.alpn)),
    h("h3", null, "Catena dei certificati"),
    r.chain.map((c, i) => h("div", { class: "key-card" },
      h("strong", null, (i === 0 ? "Server: " : "Intermedio: ") + c.subject),
      h("dl", { class: "dlist" },
        row("Emesso da", c.issuer + (c.selfSigned ? " (autofirmato)" : "")),
        i === 0 && row("Nomi coperti", (c.sans || []).join(", ")),
        row("Validità", `${fmtDay(c.notBefore)} → ${fmtDay(c.notAfter)} (${c.daysLeft < 0 ? "scaduto" : c.daysLeft + " giorni"})`),
        row("Chiave", c.key + (c.pq ? " · post-quantum" : "")),
        row("Firma", c.signature),
        row("SHA-256", c.sha256, true)))),
    leaf && leaf.daysLeft >= 0 && h("p", { class: "muted small" }, "Scade il " + fmtDay(leaf.notAfter) + "."));
}

// N6: ping continuo con grafico
function pingPane(body, n) {
  const target = netHostInput(n);
  const btn = h("button", { type: "submit", class: "primary" }, "Avvia");
  const err = h("div", { class: "err" });
  const stats = h("div", { class: "ping-stats" });
  const chart = h("div", { class: "spark-box" });
  const samples = [];
  const MAX = 90;
  const draw = () => {
    const ok = samples.filter((s) => s != null);
    const lost = samples.length - ok.length;
    const avg = ok.length ? ok.reduce((a, b) => a + b, 0) / ok.length : 0;
    stats.replaceChildren(
      h("span", null, "Inviati ", h("b", null, String(samples.length))),
      h("span", null, "Persi ", h("b", { class: lost ? "bad" : "" }, `${lost} (${samples.length ? Math.round(lost * 100 / samples.length) : 0}%)`)),
      h("span", null, "Min ", h("b", null, ok.length ? fmtLatency(Math.min(...ok)) : "—")),
      h("span", null, "Media ", h("b", null, ok.length ? fmtLatency(avg) : "—")),
      h("span", null, "Max ", h("b", null, ok.length ? fmtLatency(Math.max(...ok)) : "—")),
      h("span", null, "Ultimo ", h("b", null, samples.length ? (samples.at(-1) == null ? "perso" : fmtLatency(samples.at(-1))) : "—")));
    chart.replaceChildren(sparkline(samples, MAX));
  };
  const tick = async () => {
    if (!n.pinging || state.net !== n) return;
    try {
      const r = await api("POST", "/api/net/ping", { host: n.host });
      if (!n.pinging) return;
      samples.push(r.ok ? r.ms : null);
      if (samples.length > MAX) samples.shift();
      err.textContent = r.ok ? "" : r.error || "";
      draw();
    } catch (e) {
      err.textContent = e.message;
      n.pinging = false;
      btn.textContent = "Avvia";
      return;
    }
    n.pingTimer = setTimeout(tick, 1000);
  };
  const toggle = () => {
    if (n.pinging) {
      stopNet();
      btn.textContent = "Avvia";
      return;
    }
    err.textContent = "";
    if (!needHost(n, target, err)) return;
    samples.length = 0;
    draw();
    n.pinging = true;
    btn.textContent = "Ferma";
    tick();
  };
  body.append(netForm(toggle, target.el, btn),
    h("p", { class: "muted small" }, "Un ping al secondo, con il grafico degli ultimi " + MAX + ": utile per vedere se una connessione è instabile o quando un server torna su dopo un riavvio."),
    err, stats, chart);
  draw();
}

/** Grafico SVG della latenza: i ping persi sono segnati in rosso in basso. */
function sparkline(samples, max) {
  const NS = "http://www.w3.org/2000/svg";
  const W = 360, H = 90;
  const svg = document.createElementNS(NS, "svg");
  svg.setAttribute("viewBox", `0 0 ${W} ${H}`);
  svg.setAttribute("class", "spark");
  svg.setAttribute("preserveAspectRatio", "none");
  const ok = samples.filter((s) => s != null);
  const top = Math.max(1, ...ok) * 1.15;
  const x = (i) => (i / Math.max(1, max - 1)) * W;
  const y = (v) => H - 4 - (v / top) * (H - 10);
  let d = "";
  samples.forEach((v, i) => {
    if (v == null) {
      const r = document.createElementNS(NS, "rect");
      r.setAttribute("x", String(x(i) - 1.5));
      r.setAttribute("y", String(H - 6));
      r.setAttribute("width", "3");
      r.setAttribute("height", "6");
      r.setAttribute("class", "lost");
      svg.append(r);
      d += " ";
      return;
    }
    d += (d === "" || d.endsWith(" ") ? "M" : "L") + x(i).toFixed(1) + "," + y(v).toFixed(1);
  });
  const path = document.createElementNS(NS, "path");
  path.setAttribute("d", d.trim());
  path.setAttribute("class", "line");
  svg.prepend(path);
  const label = document.createElementNS(NS, "text");
  label.setAttribute("x", "4");
  label.setAttribute("y", "12");
  label.textContent = ok.length ? fmtLatency(top / 1.15) : "";
  svg.append(label);
  return svg;
}

// N7: Wake-on-LAN
function wolPane(body, n) {
  const withMac = allServers().filter((s) => s.mac);
  const sel = h("select", { "aria-label": "Server" },
    h("option", { value: "" }, "MAC manuale…"),
    withMac.map((s) => h("option", { value: s.id }, s.name + " · " + s.mac)));
  sel.value = withMac.some((s) => s.id === n.serverId) ? n.serverId : "";
  const mac = h("input", { type: "text", class: "net-mac", value: n.wolMac || "", placeholder: "aa:bb:cc:dd:ee:ff", spellcheck: "false", "aria-label": "Indirizzo MAC" });
  const bcast = h("input", { type: "text", class: "net-dns", value: n.wolBroadcast || "", placeholder: "broadcast: automatico", spellcheck: "false", title: "Facoltativo, es. 192.168.1.255. Senza: tutte le reti locali", "aria-label": "Broadcast" });
  const sync = () => { mac.hidden = sel.value !== ""; };
  sel.addEventListener("change", sync);
  mac.addEventListener("input", () => { n.wolMac = mac.value.trim(); });
  bcast.addEventListener("input", () => { n.wolBroadcast = bcast.value.trim(); });
  sync();
  const err = h("div", { class: "err" });
  const out = h("div");
  const run = async () => {
    err.textContent = "";
    out.replaceChildren();
    try {
      const r = await api("POST", "/api/net/wol", sel.value ? { serverId: sel.value, broadcast: bcast.value.trim() } : { mac: mac.value.trim(), broadcast: bcast.value.trim() });
      out.append(h("div", { class: "verdict good" }, "Pacchetto inviato a " + r.mac), h("div", { class: "muted small" }, "Destinazioni: " + r.sentTo.join(", ")));
    } catch (e) {
      err.textContent = e.message;
    }
  };
  body.append(netForm(run, sel, mac, bcast, h("button", { type: "submit", class: "primary" }, "Accendi")),
    h("p", { class: "muted small" }, "Invia il «magic packet» che accende un PC spento sulla stessa rete locale. Il PC deve avere Wake-on-LAN attivo nel BIOS e nella scheda di rete. Il MAC di un server si salva nella sua modifica (✏️)."),
    withMac.length === 0 && h("p", { class: "muted small" }, "Nessun server ha ancora un indirizzo MAC."),
    err, out);
}

// N8: calcolatore di subnet (solo nel browser)
function subnetPane(body, n) {
  const input = h("input", { type: "text", class: "net-host", value: n.subnet || "", placeholder: "192.168.1.10/24 · 10.0.0.5 255.255.252.0 · 2001:db8::1/64", spellcheck: "false", "aria-label": "Indirizzo e prefisso" });
  const out = h("div");
  const calc = () => {
    n.subnet = input.value.trim();
    out.replaceChildren();
    if (!n.subnet) return;
    const r = subnetInfo(n.subnet);
    if (r.error) { out.append(h("div", { class: "err" }, r.error)); return; }
    out.append(r.note ? h("div", { class: "muted small" }, r.note) : "",
      h("dl", { class: "dlist" }, r.rows.map(([label, value]) => drow(label, value, { cls: "mono wrap" }))));
  };
  input.addEventListener("input", calc);
  body.append(netForm(calc, input),
    h("p", { class: "muted small" }, "Rete, broadcast, primo e ultimo indirizzo utilizzabile, maschera e numero di host. Funziona anche con IPv6. Il calcolo avviene nel browser."),
    out);
  calc();
}

function parseIPv4(s) {
  const m = /^(\d{1,3})\.(\d{1,3})\.(\d{1,3})\.(\d{1,3})$/.exec(s);
  if (!m) return null;
  const p = m.slice(1).map(Number);
  if (p.some((x) => x > 255)) return null;
  return p[0] * 16777216 + p[1] * 65536 + p[2] * 256 + p[3];
}

function fmtIPv4(v) {
  return [v >>> 24, (v >>> 16) & 255, (v >>> 8) & 255, v & 255].join(".");
}

function parseIPv6(s) {
  if (!/^[0-9a-fA-F:]+$/.test(s)) return null;
  const parts = s.split("::");
  if (parts.length > 2) return null;
  const head = parts[0] ? parts[0].split(":") : [];
  const tail = parts.length === 2 && parts[1] ? parts[1].split(":") : [];
  if (parts.length === 1 ? head.length !== 8 : head.length + tail.length > 7) return null;
  const groups = [...head, ...Array(8 - head.length - tail.length).fill("0"), ...tail];
  let v = 0n;
  for (const g of groups) {
    if (!/^[0-9a-fA-F]{1,4}$/.test(g)) return null;
    v = (v << 16n) | BigInt(parseInt(g, 16));
  }
  return v;
}

/** Forma compatta di un IPv6 (RFC 5952): zeri iniziali tolti, la serie di zeri più lunga diventa "::". */
function fmtIPv6(v) {
  const g = [];
  for (let i = 7; i >= 0; i--) g.push(Number((v >> BigInt(i * 16)) & 0xffffn).toString(16));
  let bs = -1, bl = 1;
  for (let i = 0; i < 8;) {
    if (g[i] !== "0") { i++; continue; }
    let j = i;
    while (j < 8 && g[j] === "0") j++;
    if (j - i > bl) { bs = i; bl = j - i; }
    i = j;
  }
  if (bs < 0) return g.join(":");
  return g.slice(0, bs).join(":") + "::" + g.slice(bs + bl).join(":");
}

function subnetInfo(text) {
  let [addr, pref, ...rest] = text.trim().split(/[\s/]+/);
  if (rest.length) return { error: "Formato: indirizzo/prefisso, es. 192.168.1.10/24" };
  let note = "";
  const ip4 = parseIPv4(addr);
  if (ip4 != null) {
    let p;
    if (pref == null) { p = 24; note = "Prefisso non indicato: uso /24."; }
    else if (/^\d{1,2}$/.test(pref)) p = Number(pref);
    else {
      const m = parseIPv4(pref);
      const inv = m == null ? -1 : (~m) >>> 0;
      if (m == null || (inv & (inv + 1)) !== 0) return { error: "Maschera non valida: " + pref };
      p = 32 - Math.round(Math.log2(inv + 1));
    }
    if (p > 32) return { error: "Il prefisso IPv4 va da 0 a 32" };
    const size = 2 ** (32 - p);
    const net = Math.floor(ip4 / size) * size;
    const bc = net + size - 1;
    const mask = 2 ** 32 - size;
    const hosts = p >= 31 ? size : size - 2;
    const first = p >= 31 ? net : net + 1;
    const last = p >= 31 ? bc : bc - 1;
    const inRange = (cidr) => { const [a, b] = cidr.split("/"); const s = 2 ** (32 - Number(b)); return Math.floor(ip4 / s) * s === parseIPv4(a); };
    const kind = inRange("192.0.2.0/24") || inRange("198.51.100.0/24") || inRange("203.0.113.0/24") ? "documentazione (solo esempi)"
      : inRange("127.0.0.0/8") ? "loopback" : inRange("10.0.0.0/8") || inRange("172.16.0.0/12") || inRange("192.168.0.0/16") ? "privato (RFC 1918)"
      : inRange("100.64.0.0/10") ? "CGNAT (operatore)" : inRange("169.254.0.0/16") ? "link-local (nessun DHCP)" : inRange("224.0.0.0/4") ? "multicast" : "pubblico";
    return {
      note, rows: [
        ["Rete", fmtIPv4(net) + "/" + p],
        ["Maschera", fmtIPv4(mask)],
        ["Wildcard", fmtIPv4(size - 1)],
        ["Broadcast", p >= 31 ? "—" : fmtIPv4(bc)],
        ["Primo host", fmtIPv4(first)],
        ["Ultimo host", fmtIPv4(last)],
        ["Host utilizzabili", hosts.toLocaleString()],
        ["Tipo", kind],
      ],
    };
  }
  const ip6 = parseIPv6(addr || "");
  if (ip6 == null) return { error: "Indirizzo non valido: usa un IPv4 o un IPv6, es. 192.168.1.10/24" };
  let p = 64;
  if (pref == null) note = "Prefisso non indicato: uso /64.";
  else if (/^\d{1,3}$/.test(pref) && Number(pref) <= 128) p = Number(pref);
  else return { error: "Il prefisso IPv6 va da 0 a 128" };
  const all = (1n << 128n) - 1n;
  const hostBits = BigInt(128 - p);
  const hostMask = (1n << hostBits) - 1n;
  const net = ip6 & (all ^ hostMask);
  const inRange = (base, bits) => (ip6 >> BigInt(128 - bits)) === (parseIPv6(base) >> BigInt(128 - bits));
  const kind = ip6 === 1n ? "loopback" : inRange("2001:db8::", 32) ? "documentazione (solo esempi)" : inRange("fe80::", 10) ? "link-local" : inRange("fc00::", 7) ? "privato (ULA)"
    : inRange("ff00::", 8) ? "multicast" : inRange("2000::", 3) ? "pubblico (globale)" : "speciale";
  return {
    note, rows: [
      ["Rete", fmtIPv6(net) + "/" + p],
      ["Primo indirizzo", fmtIPv6(net)],
      ["Ultimo indirizzo", fmtIPv6(net | hostMask)],
      ["Indirizzi", "2^" + (128 - p) + (128 - p <= 64 ? " = " + (1n << hostBits).toLocaleString() : "")],
      ["Tipo", kind],
    ],
  };
}

const NET_PANES = { scan: scanPane, port: portPane, dns: dnsPane, trace: tracePane, nmap: nmapPane, tls: tlsPane, ping: pingPane, wol: wolPane, subnet: subnetPane };

/** Wake-on-LAN del server (pulsante nel dettaglio). */
async function wakeServer(id) {
  try {
    const r = await api("POST", "/api/net/wol", { serverId: id });
    toast("Wake-on-LAN inviato a " + r.mac + " ✓");
  } catch (e) {
    showError(e);
  }
}

$("#btn-net").addEventListener("click", () => openNet());
