// Package web embeds the UI files into the binary so Klyro ships as a single file.
package web

import "embed"

//go:embed index.html app.js style.css
var FS embed.FS
