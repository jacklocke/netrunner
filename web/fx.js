"use strict";
/*
 * Netrunner mode: gli effetti del tema "netrunner" (web/themes/netrunner.css).
 *
 * Tutto parte solo con quel tema attivo e sparisce appena si cambia tema:
 * sequenza di avvio, HUD con telemetria e radar, mirino che segue il mouse,
 * testo che si decifra, pannello che si strappa, onde d'urto quando un server
 * cade o torna su, glitch improvvisi, pioggia di codice (rara) e suoni
 * sintetizzati (spenti per default, in Impostazioni → Aspetto).
 *
 * È solo decorazione: niente click intercettati (pointer-events: none),
 * nessuna rete, nessun dato salvato tranne la preferenza dei suoni. Con
 * "movimenti ridotti" nel sistema restano solo gli elementi fermi.
 */
(function () {
  const root = document.documentElement;
  const reduced = matchMedia("(prefers-reduced-motion: reduce)");
  const isOn = () => root.dataset.theme === "netrunner";
  const calm = () => reduced.matches;
  const zoom = () => (typeof uiZoom === "function" ? uiZoom() : 1);

  const HEX = "0123456789ABCDEF";
  const GLYPHS = "ｱｲｳｴｵｶｷｸｹｺｻｼｽｾｿﾀﾁﾂﾃﾄﾅﾆﾇﾈﾉ0123456789ABCDEF<>/|=+*#$%";
  const pick = (s) => s[Math.floor(Math.random() * s.length)];
  const hex = (n) => { let o = ""; for (let i = 0; i < n; i++) o += pick(HEX); return o; };
  const pad = (n, w = 3) => String(n).padStart(w, "0");
  const make = (tag, cls, text) => {
    const e = document.createElement(tag);
    if (cls) e.className = cls;
    if (text != null) e.textContent = text;
    return e;
  };

  let fx = null; // elementi dell'HUD, quando attivo
  const timers = new Set();
  const later = (fn, ms) => {
    const t = setTimeout(() => { timers.delete(t); fn(); }, ms);
    timers.add(t);
    return t;
  };

  // ------------------------------------------------------------ suoni

  const sfx = { ctx: null, last: 0 };
  function audio() {
    if (localStorage.getItem("nr.sfx") !== "on" || !isOn()) return null;
    if (!sfx.ctx) {
      try { sfx.ctx = new AudioContext(); } catch { return null; }
    }
    if (sfx.ctx.state === "suspended") sfx.ctx.resume().catch(() => {});
    return sfx.ctx.state === "running" ? sfx.ctx : null;
  }

  function tone(type, f0, f1, dur, vol, delay = 0) {
    const ac = audio();
    if (!ac) return;
    const t = ac.currentTime + delay;
    const o = ac.createOscillator(), g = ac.createGain();
    o.type = type;
    o.frequency.setValueAtTime(f0, t);
    if (f1 !== f0) o.frequency.exponentialRampToValueAtTime(f1, t + dur);
    g.gain.setValueAtTime(0.0001, t);
    g.gain.exponentialRampToValueAtTime(vol, t + 0.01);
    g.gain.exponentialRampToValueAtTime(0.0001, t + dur);
    o.connect(g).connect(ac.destination);
    o.start(t);
    o.stop(t + dur + 0.02);
  }

  function noise(dur, f0, f1, vol) {
    const ac = audio();
    if (!ac) return;
    const t = ac.currentTime;
    const buf = ac.createBuffer(1, Math.ceil(ac.sampleRate * dur), ac.sampleRate);
    const d = buf.getChannelData(0);
    for (let i = 0; i < d.length; i++) d[i] = Math.random() * 2 - 1;
    const src = ac.createBufferSource();
    src.buffer = buf;
    const bp = ac.createBiquadFilter();
    bp.type = "bandpass";
    bp.Q.value = 2;
    bp.frequency.setValueAtTime(f0, t);
    bp.frequency.exponentialRampToValueAtTime(f1, t + dur);
    const g = ac.createGain();
    g.gain.setValueAtTime(vol, t);
    g.gain.exponentialRampToValueAtTime(0.0001, t + dur);
    src.connect(bp).connect(g).connect(ac.destination);
    src.start(t);
  }

  const SOUND = {
    hover() {
      const n = performance.now();
      if (n - sfx.last < 70) return;
      sfx.last = n;
      tone("sine", 1800, 2400, 0.03, 0.012);
    },
    click() { tone("square", 700, 220, 0.07, 0.025); },
    panel() { noise(0.18, 400, 4000, 0.045); tone("sine", 220, 660, 0.12, 0.018); },
    glitch() { noise(0.12, 2500, 300, 0.035); },
    down() { tone("sawtooth", 440, 440, 0.14, 0.035); tone("sawtooth", 330, 330, 0.24, 0.035, 0.16); },
    up() { tone("sine", 880, 880, 0.08, 0.025); tone("sine", 1320, 1320, 0.16, 0.025, 0.08); },
    boot() {
      tone("sawtooth", 55, 880, 1.4, 0.025);
      noise(1.2, 200, 6000, 0.018);
      later(() => {
        tone("sine", 523, 523, 0.6, 0.025);
        tone("sine", 784, 784, 0.6, 0.02);
        tone("sine", 1046, 1046, 0.7, 0.016);
      }, 1500);
    },
  };

  // ------------------------------------------------------------ HUD

  function buildHud() {
    const back = make("div", "fx-back"), front = make("div", "fx-front");
    back.setAttribute("aria-hidden", "true");
    front.setAttribute("aria-hidden", "true");

    // Dietro i pannelli: telemetria che scorre, radar, scritta enorme.
    const lines = [];
    for (let i = 0; i < 48; i++) {
      lines.push(`${hex(4)}:${hex(4)}  ${hex(8)}  ${pick(["OK", "OK", "OK", "SYN", "ACK", "ICE", "RX", "TX", "AUTH", "PING"])}`);
    }
    const block = lines.join("\n");
    const tele = make("div", "fx-tele");
    tele.append(make("pre", null, block + "\n" + block));
    back.append(tele, make("div", "fx-radar"), make("div", "fx-watermark", "NETRUNNER"));

    // Davanti: angoli dello schermo, mirino, lettura di stato.
    for (const c of ["tl", "tr", "bl", "br"]) front.append(make("div", "fx-corner " + c));
    const crossX = make("div", "fx-cross x"), crossY = make("div", "fx-cross y");
    const reticle = make("div", "fx-reticle"), coord = make("span", "fx-coord");
    reticle.append(coord);
    const readout = make("div", "fx-readout");
    front.append(crossX, crossY, reticle, readout);

    document.body.append(back, front);
    return { back, front, crossX, crossY, reticle, coord, readout };
  }

  let mx = 0, my = 0, moveRaf = 0;
  function onMove(e) {
    mx = e.clientX;
    my = e.clientY;
    if (fx) fx.reticle.classList.toggle("lock", !!e.target.closest?.("button, .row, a, input, select, textarea, .chip"));
    if (moveRaf) return;
    moveRaf = requestAnimationFrame(() => {
      moveRaf = 0;
      if (!fx) return;
      const z = zoom(), x = mx / z, y = my / z;
      fx.front.classList.add("pointer");
      fx.crossX.style.transform = `translateY(${y}px)`;
      fx.crossY.style.transform = `translateX(${x}px)`;
      fx.reticle.style.transform = `translate(${x}px, ${y}px)`;
      fx.coord.textContent = `X${pad(Math.round(x), 4)} Y${pad(Math.round(y), 4)}`;
    });
  }

  function updateReadout() {
    if (!fx) return;
    let up = 0, down = 0, total = 0;
    if (typeof serverIndex !== "undefined" && typeof pingInfo === "function") {
      for (const entry of serverIndex.values()) {
        total++;
        const st = pingInfo(entry.server).state;
        if (st === "up") up++;
        else if (st === "down") down++;
      }
    }
    const t = new Date().toLocaleTimeString("it-IT", { hour12: false });
    fx.readout.textContent = `NODI ${pad(total)}  ▲${pad(up)}  ▼${pad(down)}  //  ${t}  //  ${hex(6)}`;
    fx.readout.classList.toggle("alert", down > 0);
  }

  // ------------------------------------------------------------ testo che si decifra

  const scrambling = new Map();
  let scrRaf = 0;
  function decrypt(el, ms) {
    if (calm() || !el || el.children.length || scrambling.has(el)) return;
    const text = el.textContent;
    if (!text.trim() || text.length > 90) return;
    scrambling.set(el, { text, t0: performance.now(), ms });
    if (!scrRaf) scrRaf = requestAnimationFrame(scrTick);
  }
  function scrTick(now) {
    scrRaf = 0;
    for (const [el, s] of scrambling) {
      const p = (now - s.t0) / s.ms;
      if (p >= 1 || !el.isConnected) {
        if (el.isConnected) el.textContent = s.text;
        scrambling.delete(el);
        continue;
      }
      const fixed = Math.floor(s.text.length * Math.max(0, p));
      let out = s.text.slice(0, fixed);
      for (let i = fixed; i < s.text.length; i++) out += /\s/.test(s.text[i]) ? s.text[i] : pick(GLYPHS);
      el.textContent = out;
    }
    if (scrambling.size) scrRaf = requestAnimationFrame(scrTick);
  }
  function unscrambleAll() {
    for (const [el, s] of scrambling) if (el.isConnected) el.textContent = s.text;
    scrambling.clear();
  }

  // ------------------------------------------------------------ pannello, ping, glitch

  function onSideChange() {
    if (!fx) return;
    SOUND.panel();
    if (calm()) return;
    const side = document.getElementById("side");
    side.classList.remove("fx-tear");
    void side.offsetWidth; // riavvia l'animazione
    side.classList.add("fx-tear");
    later(() => side.classList.remove("fx-tear"), 450);
    // Lo schermo legge il pannello solo a decifratura finita.
    side.setAttribute("aria-busy", "true");
    let i = 0;
    for (const e of side.querySelectorAll("h2, h3, .dlist dt, .dlist dd, .field > label")) {
      if (i > 40) break;
      decrypt(e, 300 + i++ * 22);
    }
    later(() => side.removeAttribute("aria-busy"), 1400);
  }

  function onPing(e) {
    if (!fx) return;
    const { res, prev } = e.detail;
    // Solo i cambi veri (su → giù, giù → su), non il primo controllo.
    if (prev === res.state || (prev !== "up" && prev !== "down") || (res.state !== "up" && res.state !== "down")) return;
    shock(res.id, res.state);
  }

  function shock(id, st) {
    if (st === "down") SOUND.down(); else SOUND.up();
    if (calm()) return;
    const z = zoom();
    let x = innerWidth / 2 / z, y = innerHeight / 2 / z;
    const dot = document.querySelector(`.tree .dot[data-ping-id="${CSS.escape(id)}"]`);
    if (dot) {
      const r = dot.getBoundingClientRect();
      x = (r.left + r.width / 2) / z;
      y = (r.top + r.height / 2) / z;
    }
    for (let k = 0; k < (st === "down" ? 3 : 1); k++) {
      const ring = make("div", "fx-shock " + st);
      ring.style.left = x + "px";
      ring.style.top = y + "px";
      ring.style.animationDelay = k * 140 + "ms";
      fx.front.append(ring);
      later(() => ring.remove(), 1700);
    }
    if (st === "down") {
      const lay = document.querySelector(".layout");
      lay.classList.add("fx-shake");
      later(() => lay.classList.remove("fx-shake"), 500);
      fx.front.classList.add("alarm");
      later(() => fx && fx.front.classList.remove("alarm"), 900);
      glitch();
    }
  }

  function glitch() {
    if (!fx || calm() || document.hidden) return;
    SOUND.glitch();
    const n = 3 + Math.floor(Math.random() * 4);
    for (let i = 0; i < n; i++) {
      const s = make("div", "fx-slice" + (Math.random() < 0.3 ? " alt" : ""));
      s.style.top = (Math.random() * 92).toFixed(1) + "%";
      s.style.height = (1 + Math.random() * 9).toFixed(1) + "%";
      s.style.setProperty("--dx", (Math.random() * 60 - 30).toFixed(0) + "px");
      s.style.animationDelay = i * 25 + "ms";
      fx.front.append(s);
      later(() => s.remove(), 360);
    }
    const lay = document.querySelector(".layout");
    lay.classList.add("fx-rgb");
    later(() => lay.classList.remove("fx-rgb"), 260);
  }

  function scheduleGlitch() {
    later(() => { glitch(); scheduleGlitch(); }, 12000 + Math.random() * 20000);
  }

  // ------------------------------------------------------------ pioggia di codice (rara)

  function rain() {
    if (!fx || calm() || document.hidden) return;
    const c = make("canvas", "fx-rain");
    fx.back.append(c);
    const cw = c.clientWidth, chh = c.clientHeight, sc = (window.devicePixelRatio || 1) * zoom();
    c.width = Math.round(cw * sc);
    c.height = Math.round(chh * sc);
    const ctx = c.getContext("2d");
    ctx.setTransform(sc, 0, 0, sc, 0, 0);
    const fs = 15, cols = Math.ceil(cw / fs);
    const drops = Array.from({ length: cols }, () => -Math.random() * (chh / fs));
    const color = getComputedStyle(root).getPropertyValue("--accent").trim() || "#00f0ff";
    ctx.font = `${fs}px "Cascadia Mono", Consolas, monospace`;
    const t0 = performance.now(), dur = 8000;
    let last = 0;
    const tick = (now) => {
      if (!fx || !c.isConnected) return;
      const p = (now - t0) / dur;
      if (p >= 1) { c.remove(); return; }
      requestAnimationFrame(tick);
      if (now - last < 45) return;
      last = now;
      c.style.opacity = String(Math.min(1, p * 5, (1 - p) * 4));
      ctx.globalCompositeOperation = "destination-out";
      ctx.fillStyle = "rgba(0,0,0,0.14)";
      ctx.fillRect(0, 0, cw, chh);
      ctx.globalCompositeOperation = "source-over";
      for (let i = 0; i < cols; i++) {
        const y = drops[i] * fs;
        if (y > 0) {
          ctx.fillStyle = color;
          ctx.fillText(pick(GLYPHS), i * fs, y - fs);
          ctx.fillStyle = "#eaffff";
          ctx.fillText(pick(GLYPHS), i * fs, y);
        }
        drops[i] += 1;
        if (y > chh && Math.random() > 0.96) drops[i] = 0;
      }
    };
    requestAnimationFrame(tick);
  }

  function scheduleRain(first) {
    // Intervallo casuale: la prima dopo 15–40 s, poi ogni 20–90 s.
    later(() => { rain(); scheduleRain(false); }, first ? 15000 + Math.random() * 25000 : 20000 + Math.random() * 70000);
  }

  // ------------------------------------------------------------ sequenza di avvio

  function boot() {
    if (calm()) return;
    document.querySelector(".fx-boot")?.remove();
    const ov = make("div", "fx-boot");
    ov.setAttribute("aria-hidden", "true");
    const logo = make("div", "fx-boot-logo");
    // Lo stesso chip del grafo e della favicon (LOGO_PIXELS in app/graph.js).
    const pixels = typeof LOGO_PIXELS !== "undefined" ? LOGO_PIXELS : [];
    logo.style.gridTemplateColumns = `repeat(${pixels[0]?.length || 1}, 16px)`;
    for (const row of pixels) {
      for (const k of row) {
        const cell = make("i", k === "." ? "" : k);
        cell.style.animationDelay = Math.round(Math.random() * 600) + "ms";
        logo.append(cell);
      }
    }
    const log = make("pre", "fx-boot-log");
    const title = make("div", "fx-boot-title", "JACK IN");
    ov.append(logo, log, title);
    document.body.append(ov);
    SOUND.boot();

    const nodes = () => (typeof serverIndex !== "undefined" ? serverIndex.size : 0);
    const lines = [
      () => `NETRUNNER OS  //  build ${hex(4)}-${hex(4)}`,
      () => "> link locale 127.0.0.1 ............. OK",
      () => "> token di sessione ................. OK",
      () => "> decrittazione servers.yaml ........ OK",
      () => `> nodi rilevati ..................... ${pad(nodes())}`,
      () => `> rompighiaccio ${hex(2)}.${hex(2)} caricato ......... OK`,
      () => "> sincronizzazione ping ............. OK",
    ];
    let li = 0, text = "", cur = "";
    let done = false;
    const finish = () => {
      if (done) return;
      done = true;
      removeEventListener("keydown", finish, true);
      removeEventListener("pointerdown", finish, true);
      ov.classList.add("out");
      later(() => ov.remove(), 520);
    };
    addEventListener("keydown", finish, true);
    addEventListener("pointerdown", finish, true);
    const type = () => {
      if (done || !ov.isConnected) return;
      if (!cur) {
        if (li >= lines.length) {
          ov.classList.add("jack");
          later(finish, 750);
          return;
        }
        cur = lines[li++]() + "\n";
      }
      text += cur.slice(0, 4);
      cur = cur.slice(4);
      log.textContent = text + "█";
      later(type, 14);
    };
    later(type, 380);
  }

  // ------------------------------------------------------------ avvio e arresto

  const handlers = [];
  const listen = (target, ev, fn, opt) => {
    target.addEventListener(ev, fn, opt);
    handlers.push(() => target.removeEventListener(ev, fn, opt));
  };
  let sideObs = null, readTimer = 0;

  function start(withBoot) {
    if (fx || !isOn()) return;
    fx = buildHud();
    root.classList.add("fx-on");
    listen(document, "pointermove", onMove, { passive: true });
    listen(document, "pointerover", (e) => { if (e.target.closest?.("button, .row")) SOUND.hover(); });
    listen(document, "pointerdown", (e) => { if (e.target.closest?.("button")) SOUND.click(); });
    listen(document, "nr:ping", onPing);
    const side = document.getElementById("side");
    if (side) {
      sideObs = new MutationObserver(onSideChange);
      sideObs.observe(side, { childList: true });
    }
    readTimer = setInterval(updateReadout, 1000);
    updateReadout();
    if (withBoot) boot();
    scheduleGlitch();
    scheduleRain(true);
  }

  function stop() {
    if (!fx) return;
    handlers.splice(0).forEach((off) => off());
    sideObs?.disconnect();
    sideObs = null;
    clearInterval(readTimer);
    timers.forEach(clearTimeout);
    timers.clear();
    unscrambleAll();
    fx.back.remove();
    fx.front.remove();
    document.querySelector(".fx-boot")?.remove();
    for (const c of ["fx-shake", "fx-rgb"]) document.querySelector(".layout")?.classList.remove(c);
    document.getElementById("side")?.classList.remove("fx-tear");
    root.classList.remove("fx-on");
    fx = null;
  }

  // Il tema può cambiare in qualsiasi momento (tendina, Alt+T, impostazioni):
  // gli effetti partono quando il suo foglio di stile è caricato.
  new MutationObserver(() => { if (!isOn()) stop(); }).observe(root, { attributes: true, attributeFilter: ["data-theme"] });
  document.getElementById("theme-css").addEventListener("load", () => { if (isOn()) start(true); });
  reduced.addEventListener("change", () => { if (fx) { stop(); start(false); } });
  if (isOn()) start(true);

  // Per provare gli effetti a mano dalla console del browser.
  window.nrFx = { boot, glitch, rain, shock, active: () => !!fx };
})();
