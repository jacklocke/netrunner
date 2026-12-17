"use strict";

/* NetRunner – frontend: avvio: va caricato per ultimo.
   Script classico (nessun build step): condivide le dichiarazioni globali con
   gli altri file di web/app/, caricati in ordine da index.html. */

// ---------------------------------------------------------------- avvio

/** Collegamenti dalla finestra desktop: #edit=<id>, #settings, #keys, #net, #net=<id>. */
function applyHash() {
  const h = location.hash.slice(1);
  if (!h) return;
  history.replaceState(null, "", location.pathname + location.search);
  const [k, v] = h.split("=");
  const id = decodeURIComponent(v || "");
  if (k === "edit" && serverIndex.has(id)) selectServer(id, "edit");
  else if (k === "settings") openSettings();
  else if (k === "keys") openKeys();
  else if (k === "net") {
    // "net=<id>" (dalla finestra desktop): strumenti già puntati su quel server.
    const s = serverIndex.get(id)?.server;
    openNet(s && isNetwork(s.protocol) ? { host: s.host, serverId: s.id } : {});
  }
}
window.addEventListener("hashchange", applyHash);

loadTree().then(connectEvents).then(applyHash).catch((e) => showBanner(e.message));
