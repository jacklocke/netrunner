// Package web contiene il frontend statico, incorporato nell'eseguibile.
package web

import "embed"

// FS contiene index.html, gli script dell'interfaccia (app/*.js, boot.js,
// fx.js), style.css e i temi in themes/.
//
//go:embed index.html boot.js app/*.js fx.js style.css favicon.svg themes/*.css
var FS embed.FS
