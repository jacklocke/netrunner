"use strict";

/* NetRunner – frontend: grafo animato sullo sfondo.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- grafo sullo sfondo

/*
 * Grafo dei server dietro l'interfaccia: un nodo per server (colore del ping),
 * uno per cartella, collegati come nell'albero. È solo decorativo (niente
 * click) e si disattiva in Impostazioni → Aspetto.
 *
 * Animazione: i nodi fluttuano (molle + repulsione sempre attive, con una
 * leggera spinta casuale), il grafo ruota piano, "pacchetti" luminosi corrono
 * lungo i collegamenti e ogni risultato del ping fa partire un'onda dal server.
 * Gira a ~30 fotogrammi al secondo, si ferma con la scheda nascosta e resta
 * statico se il sistema chiede movimenti ridotti.
 */
const graph = {
  nodes: [], edges: [], index: new Map(), pos: new Map(),
  packets: [], ripples: [], angle: 0,
  col: null, match: null, cam: null,
  running: 0, frame: 0, last: 0, w: 0, hgt: 0, scale: 0,
};
const GRAPH_FPS_MS = 33;      // ~30 fotogrammi al secondo
const GRAPH_PHYSICS_MAX = 400; // oltre questo numero di nodi niente fisica (resta il resto)
const reducedMotion = matchMedia("(prefers-reduced-motion: reduce)");

function graphEnabled() {
  return localStorage.getItem("nr.graph") !== "off";
}

function setGraphEnabled(on) {
  localStorage.setItem("nr.graph", on ? "on" : "off");
  document.documentElement.dataset.graph = on ? "on" : "off";
  if (on) graphRebuild(); else graphStop();
}

/** Ricostruisce nodi e collegamenti dalla configurazione e ricalcola la disposizione. */
function graphRebuild() {
  if (!graphEnabled() || !state.cfg) return;
  const nodes = [{ key: "root", kind: "root" }];
  const edges = [];
  const walk = (folder, parent) => {
    for (const f of folder.folders || []) {
      const i = nodes.push({ key: "f:" + f.id, kind: "folder" }) - 1;
      edges.push([parent, i, 70]);
      walk(f, i);
    }
    for (const s of folder.servers || []) {
      const i = nodes.push({ key: "s:" + s.id, kind: "server", server: s }) - 1;
      edges.push([parent, i, 36]);
    }
  };
  walk(state.cfg.root, 0);

  // Stessa struttura di prima (es. cambiati solo nome, host o tag di un
  // server): si aggiornano i dati dei nodi e il grafo continua com'era.
  const sig = nodes.map((n) => n.key).join("|") + "#" + edges.map(([a, b]) => a + ">" + b).join(",");
  if (sig === graph.sig && graph.nodes.length === nodes.length) {
    nodes.forEach((n, i) => { if (n.server) graph.nodes[i].server = n.server; });
    graphRefreshMatches();
    graphStart();
    return;
  }

  // Posizioni iniziali: quelle di prima per i nodi già noti, vicino al genitore per i nuovi.
  const parentOf = new Map(edges.map(([a, b]) => [b, a]));
  let known = 0;
  nodes.forEach((n, i) => {
    n.vx = 0;
    n.vy = 0;
    n.ph = Math.random() * Math.PI * 2; // fase della fluttuazione
    const old = graph.pos.get(n.key);
    if (old) { n.x = old.x; n.y = old.y; known++; return; }
    const p = i ? nodes[parentOf.get(i)] : null;
    const a = Math.random() * Math.PI * 2;
    n.x = (p ? p.x : 0) + Math.cos(a) * 30;
    n.y = (p ? p.y : 0) + Math.sin(a) * 30;
  });
  // Se quasi tutti i nodi hanno già una posizione basta assestare quelli
  // nuovi: pochi passi e piccoli, così il resto del grafo non salta.
  graphLayout(nodes, edges, known >= nodes.length / 2 ? { ticks: 40, temp: 0.25 } : {});
  graph.sig = sig;
  graph.nodes = nodes;
  graph.edges = edges;
  graph.index = new Map(nodes.map((n, i) => [n.key, i]));
  graph.parent = parentOf;
  graph.pos = new Map(nodes.map((n) => [n.key, { x: n.x, y: n.y }]));
  graph.packets = [];
  graph.ripples = [];
  graph.cam = null;
  graphRefreshMatches();
  graphStart();
}

/** Forze del grafo: repulsione tra tutti i nodi, molle sui collegamenti, attrazione verso il centro. */
function graphForces(nodes, edges) {
  const n = nodes.length;
  const fx = new Float64Array(n), fy = new Float64Array(n);
  for (let i = 0; i < n; i++) {
    for (let j = i + 1; j < n; j++) {
      let dx = nodes[i].x - nodes[j].x, dy = nodes[i].y - nodes[j].y;
      let d2 = dx * dx + dy * dy;
      if (d2 < 0.01) { dx = Math.random() - 0.5; dy = Math.random() - 0.5; d2 = 0.5; }
      const f = 900 / d2;
      fx[i] += dx * f; fy[i] += dy * f;
      fx[j] -= dx * f; fy[j] -= dy * f;
    }
  }
  for (const [a, b, len] of edges) {
    const dx = nodes[b].x - nodes[a].x, dy = nodes[b].y - nodes[a].y;
    const d = Math.sqrt(dx * dx + dy * dy) || 0.01;
    const f = (d - len) * 0.08 / d;
    fx[a] += dx * f; fy[a] += dy * f;
    fx[b] -= dx * f; fy[b] -= dy * f;
  }
  for (let i = 0; i < n; i++) {
    fx[i] -= nodes[i].x * 0.01;
    fy[i] -= nodes[i].y * 0.01;
  }
  return [fx, fy];
}

/**
 * Disposizione calcolata subito: spostamenti sempre più piccoli fino
 * all'equilibrio. opts.ticks e opts.temp (0–1) limitano passi e ampiezza,
 * per assestare un grafo già disposto.
 */
function graphLayout(nodes, edges, opts = {}) {
  const n = nodes.length;
  const ticks = opts.ticks ?? (n > 800 ? 60 : n > 300 ? 120 : 250);
  const start = opts.temp ?? 1;
  for (let t = 0; t < ticks; t++) {
    const temp = start * (1 - t / ticks);
    const [fx, fy] = graphForces(nodes, edges);
    for (let i = 0; i < n; i++) {
      const m = Math.sqrt(fx[i] * fx[i] + fy[i] * fy[i]) || 1;
      const step = Math.min(m, 12 * temp + 0.5);
      nodes[i].x += fx[i] / m * step;
      nodes[i].y += fy[i] / m * step;
    }
  }
}

/** Colori del tema in forma rgb() (il canvas non capisce var() e non sempre color-mix()). */
function graphColors() {
  const probe = h("span", { style: "display:none" });
  document.body.append(probe);
  const get = (name) => { probe.style.color = "var(" + name + ")"; return getComputedStyle(probe).color; };
  const col = {
    edge: get("--border-strong"), root: get("--accent-2"), folder: get("--accent"), packet: get("--accent"), bg: get("--bg"),
    up: get("--st-up"), down: get("--st-down"), off: get("--st-off"),
  };
  probe.remove();
  return col;
}

/** Server che corrispondono a ricerca e filtri (null = nessun filtro attivo). */
function graphRefreshMatches() {
  const tokens = filtering() ? queryTokens() : null;
  graph.match = tokens
    ? new Set(graph.nodes.filter((n) => n.kind === "server" && serverMatches(n.server, tokens)).map((n) => n.key))
    : null;
}

/** Ricerca, filtri, finestra o tema cambiati: aggiorna il disegno. */
function graphDraw() {
  graphRefreshMatches();
  graphStart();
}

/** Risultato del ping: un'onda parte dal server (verde se risponde, rossa se no). */
function graphPing(res) {
  const i = graph.index.get("s:" + res.id);
  if (i === undefined) return;
  if (res.state === "up" || res.state === "down") graph.ripples.push({ i, age: 0, color: res.state });
  graphStart();
}

function graphStart() {
  if (!graphEnabled() || !graph.nodes.length) return;
  if (reducedMotion.matches) {
    // Movimenti ridotti: un solo disegno statico, senza animazione.
    graphStop();
    graph.ripples = [];
    if (!graph.frame) graph.frame = requestAnimationFrame((now) => { graph.frame = 0; graphPaint(now, false); });
    return;
  }
  if (!graph.running) graph.running = requestAnimationFrame(graphTick);
}

function graphStop() {
  cancelAnimationFrame(graph.running);
  graph.running = 0;
}

function graphTick(now) {
  graph.running = 0;
  if (!graphEnabled() || document.hidden || reducedMotion.matches) return;
  graph.running = requestAnimationFrame(graphTick);
  if (now - graph.last < GRAPH_FPS_MS) return;
  const dt = graph.last ? Math.min(3, (now - graph.last) / GRAPH_FPS_MS) : 1;
  graph.last = now;
  graphStep(now, dt);
  graphPaint(now, true);
}

/** Un passo dell'animazione: fisica, rotazione, pacchetti e onde. */
function graphStep(now, dt) {
  const { nodes, edges } = graph;
  if (nodes.length <= GRAPH_PHYSICS_MAX) {
    const [fx, fy] = graphForces(nodes, edges);
    for (let i = 0; i < nodes.length; i++) {
      const n = nodes[i];
      // Spinta lenta e diversa per ogni nodo: il grafo "respira".
      const wx = Math.sin(now / 2300 + n.ph) * 2.2, wy = Math.cos(now / 2900 + n.ph * 1.3) * 2.2;
      n.vx = (n.vx + (fx[i] + wx) * 0.02 * dt) * 0.86;
      n.vy = (n.vy + (fy[i] + wy) * 0.02 * dt) * 0.86;
      const v = Math.hypot(n.vx, n.vy);
      if (v > 2) { n.vx *= 2 / v; n.vy *= 2 / v; }
      n.x += n.vx * dt;
      n.y += n.vy * dt;
    }
  }
  graph.angle += 0.0006 * dt;

  // Pacchetti: nascono a caso sui collegamenti e corrono verso il figlio.
  // In Netrunner mode il traffico è molto più fitto.
  const fx = currentTheme() === "netrunner";
  const cap = fx ? 120 : 40, rate = fx ? Math.min(1, edges.length * 0.04) : Math.min(0.5, edges.length * 0.012);
  for (let k = fx ? 2 : 1; k > 0 && edges.length && graph.packets.length < cap; k--) {
    if (Math.random() >= rate * dt) continue;
    graph.packets.push({ e: Math.floor(Math.random() * edges.length), t: 0, sp: 0.012 + Math.random() * 0.02 });
  }
  graph.packets = graph.packets.filter((p) => (p.t += p.sp * dt) < 1);
  graph.ripples = graph.ripples.filter((r) => (r.age += dt / 45) < 1);
}

function graphPaint(now, animated) {
  const canvas = $("#graph-bg");
  const { nodes, edges } = graph;
  if (!canvas || !nodes.length) return;
  const scale = (window.devicePixelRatio || 1) * uiZoom();
  const w = canvas.clientWidth, hgt = canvas.clientHeight;
  if (!w || !hgt) return;
  if (w !== graph.w || hgt !== graph.hgt || scale !== graph.scale) {
    // Ridimensionare il canvas lo svuota ed è costoso: solo quando serve.
    canvas.width = Math.round(w * scale);
    canvas.height = Math.round(hgt * scale);
    Object.assign(graph, { w, hgt, scale });
  }
  if (!graph.col) graph.col = graphColors();
  const col = graph.col;
  const ctx = canvas.getContext("2d");
  ctx.setTransform(scale, 0, 0, scale, 0, 0);
  ctx.clearRect(0, 0, w, hgt);

  // Rotazione attorno al centro, poi inquadratura sull'area dell'albero (la
  // parte della finestra dove il grafo si vede meglio).
  const cos = Math.cos(graph.angle), sin = Math.sin(graph.angle);
  const rx = new Float64Array(nodes.length), ry = new Float64Array(nodes.length);
  let minX = Infinity, minY = Infinity, maxX = -Infinity, maxY = -Infinity;
  nodes.forEach((n, i) => {
    rx[i] = n.x * cos - n.y * sin;
    ry[i] = n.x * sin + n.y * cos;
    minX = Math.min(minX, rx[i]); maxX = Math.max(maxX, rx[i]);
    minY = Math.min(minY, ry[i]); maxY = Math.max(maxY, ry[i]);
  });
  const area = $(".tree-panel").getBoundingClientRect();
  const z = uiZoom();
  const ax = area.left / z, ay = area.top / z, aw = area.width / z || w, ah = area.height / z || hgt;
  const pad = 60;
  const k = Math.min((aw - 2 * pad) / Math.max(1, maxX - minX), (ah - 2 * pad) / Math.max(1, maxY - minY), 2.2);
  const target = { k, cx: (minX + maxX) / 2, cy: (minY + maxY) / 2 };
  // L'inquadratura segue il grafo con dolcezza, senza scatti.
  const cam = graph.cam = graph.cam && animated
    ? { k: graph.cam.k + (target.k - graph.cam.k) * 0.05, cx: graph.cam.cx + (target.cx - graph.cam.cx) * 0.05, cy: graph.cam.cy + (target.cy - graph.cam.cy) * 0.05 }
    : target;
  const X = (i) => ax + aw / 2 + (rx[i] - cam.cx) * cam.k;
  const Y = (i) => ay + ah / 2 + (ry[i] - cam.cy) * cam.k;
  const dim = (n) => graph.match && n.kind === "server" && !graph.match.has(n.key);
  // Netrunner mode: bagliore (finché i nodi sono pochi) e server selezionato evidenziato.
  const fx = currentTheme() === "netrunner";
  const bloom = fx && nodes.length < 300;
  const sel = fx && state.selected ? graph.index.get("s:" + state.selected) : undefined;

  ctx.lineWidth = 1;
  ctx.strokeStyle = col.edge;
  for (const [a, b] of edges) {
    ctx.globalAlpha = dim(nodes[b]) ? 0.25 : 0.8;
    ctx.beginPath();
    ctx.moveTo(X(a), Y(a));
    ctx.lineTo(X(b), Y(b));
    ctx.stroke();
  }

  if (sel !== undefined) {
    // Percorso dal server selezionato al centro, acceso.
    ctx.globalAlpha = 1;
    ctx.strokeStyle = col.root;
    ctx.beginPath();
    for (let i = sel; graph.parent.has(i); i = graph.parent.get(i)) {
      ctx.moveTo(X(i), Y(i));
      ctx.lineTo(X(graph.parent.get(i)), Y(graph.parent.get(i)));
    }
    // Alone: una linea larga e tenue sotto quella piena (shadowBlur costa troppo).
    ctx.lineWidth = 7;
    ctx.globalAlpha = 0.18;
    ctx.stroke();
    ctx.lineWidth = 2;
    ctx.globalAlpha = 1;
    ctx.stroke();
    ctx.lineWidth = 1;
  }

  if (animated) {
    // Pacchetti con una scia: sommati in "lighter" brillano sopra le linee.
    ctx.globalCompositeOperation = "lighter";
    ctx.fillStyle = col.packet;
    const halo = bloom && graphGlow(col.packet);
    for (const p of graph.packets) {
      const [a, b] = edges[p.e];
      if (halo) {
        ctx.globalAlpha = dim(nodes[b]) ? 0.2 : 0.9;
        ctx.drawImage(halo, X(a) + (X(b) - X(a)) * p.t - 8, Y(a) + (Y(b) - Y(a)) * p.t - 8, 16, 16);
      }
      for (let s = 0; s < 4; s++) {
        const t = p.t - s * 0.04;
        if (t < 0) break;
        ctx.globalAlpha = (1 - s / 4) * (dim(nodes[b]) ? 0.3 : 1);
        ctx.beginPath();
        ctx.arc(X(a) + (X(b) - X(a)) * t, Y(a) + (Y(b) - Y(a)) * t, 2.2 - s * 0.4, 0, Math.PI * 2);
        ctx.fill();
      }
    }
    // Onde del ping.
    ctx.lineWidth = 1.5;
    for (const r of graph.ripples) {
      ctx.globalAlpha = (1 - r.age) * 0.9;
      ctx.strokeStyle = col[r.color];
      ctx.beginPath();
      ctx.arc(X(r.i), Y(r.i), 4 + r.age * 26, 0, Math.PI * 2);
      ctx.stroke();
    }
    ctx.globalCompositeOperation = "source-over";
  }

  const blink = animated ? 0.55 + 0.45 * Math.sin(now / 280) : 1;
  nodes.forEach((n, i) => {
    ctx.globalAlpha = dim(n) ? 0.2 : 1;
    if (n.kind === "root") {
      graphLogo(ctx, X(i), Y(i), col);
    } else if (n.kind === "folder") {
      // Cartelle: quadrati.
      ctx.fillStyle = col.folder;
      ctx.fillRect(X(i) - 4.5, Y(i) - 4.5, 9, 9);
    } else {
      // Server: cerchi, con il colore del ping; quelli giù lampeggiano.
      const st = pingInfo(n.server).state;
      if (st === "down" && !dim(n)) ctx.globalAlpha = blink;
      const c = col[st === "up" || st === "down" ? st : "off"];
      if (bloom && (st === "up" || st === "down")) ctx.drawImage(graphGlow(c), X(i) - 11, Y(i) - 11, 22, 22);
      ctx.fillStyle = c;
      ctx.beginPath();
      ctx.arc(X(i), Y(i), 3.5, 0, Math.PI * 2);
      ctx.fill();
    }
  });

  if (sel !== undefined) {
    // Mirino rotante sul server selezionato.
    const x = X(sel), y = Y(sel), a0 = animated ? now / 450 : 0;
    const r = 11 + (animated ? Math.sin(now / 220) * 1.5 : 0);
    ctx.globalAlpha = 1;
    ctx.strokeStyle = col.root;
    ctx.lineWidth = 1.5;
    if (bloom) ctx.drawImage(graphGlow(col.root), x - 22, y - 22, 44, 44);
    for (let q = 0; q < 4; q++) {
      ctx.beginPath();
      ctx.arc(x, y, r, a0 + q * Math.PI / 2, a0 + q * Math.PI / 2 + 0.9);
      ctx.stroke();
    }
    ctx.globalAlpha = 0.35;
    ctx.beginPath();
    ctx.arc(x, y, r + 7, 0, Math.PI * 2);
    ctx.stroke();
  }
  ctx.globalAlpha = 1;
}

/** Alone luminoso di un colore, disegnato una volta e riusato (molto più veloce di shadowBlur). */
function graphGlow(color) {
  graph.glow ||= new Map();
  let g = graph.glow.get(color);
  if (!g) {
    g = document.createElement("canvas");
    g.width = g.height = 64;
    const c = g.getContext("2d");
    const grad = c.createRadialGradient(32, 32, 0, 32, 32, 32);
    grad.addColorStop(0, color);
    grad.addColorStop(0.25, color.replace(/^rgb\((.*)\)$/, "rgba($1, 0.45)"));
    grad.addColorStop(1, "rgba(0, 0, 0, 0)");
    c.fillStyle = grad;
    c.fillRect(0, 0, 64, 64);
    graph.glow.set(color, g);
  }
  return g;
}

/**
 * Logo di NetRunner (lo stesso della favicon e dell'avvio di Netrunner mode):
 * un chip in pixel-art. c = corpo e piedini, m = nucleo, . = vuoto.
 */
const LOGO_PIXELS = [
  "..c.c.c..",
  ".ccccccc.",
  "cc.....cc",
  ".c.mmm.c.",
  "cc.mmm.cc",
  ".c.mmm.c.",
  "cc.....cc",
  ".ccccccc.",
  "..c.c.c..",
];

/** Disegna il logo al centro del grafo, con i colori del tema attivo. */
function graphLogo(ctx, x, y, col) {
  const cell = 3.6, step = 4.2;
  const w = (LOGO_PIXELS[0].length - 1) * step + cell, hgt = (LOGO_PIXELS.length - 1) * step + cell;
  ctx.fillStyle = col.bg;
  ctx.fillRect(x - w / 2 - 3, y - hgt / 2 - 3, w + 6, hgt + 6);
  LOGO_PIXELS.forEach((row, r) => [...row].forEach((k, c) => {
    if (k === ".") return;
    ctx.fillStyle = k === "c" ? col.folder : col.root;
    ctx.fillRect(x - w / 2 + c * step, y - hgt / 2 + r * step, cell, cell);
  }));
}

window.addEventListener("resize", graphStart);
document.addEventListener("visibilitychange", () => { if (!document.hidden) graphStart(); });
reducedMotion.addEventListener("change", graphStart);
$("#theme-css").addEventListener("load", () => { graph.col = null; graphStart(); });
