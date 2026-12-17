"use strict";
/* Caricato nell'head, prima del primo disegno: applica tema, densità e
   dimensioni salvate per evitare lampi di colore. È un file a parte (non
   inline) per poter usare una Content-Security-Policy senza 'unsafe-inline'. */
(function () {
  var t = localStorage.getItem("nr.theme") || "neon";
  var d = localStorage.getItem("nr.density") || "compatta";
  if (!/^[a-z0-9-]+$/.test(t)) t = "neon";
  document.documentElement.dataset.theme = t;
  document.documentElement.dataset.density = d;
  document.documentElement.dataset.graph = localStorage.getItem("nr.graph") === "off" ? "off" : "on";
  document.getElementById("theme-css").href = "themes/" + t + ".css";
  var fsc = parseFloat(localStorage.getItem("nr.fontScale")) || 1;
  var zm = parseFloat(localStorage.getItem("nr.uiZoom")) || 1;
  document.documentElement.style.setProperty("--font-scale", fsc);
  document.documentElement.style.setProperty("--ui-zoom", zm);
})();
