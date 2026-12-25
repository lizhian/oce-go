package api

import "embed"

const panelDir = "panel"

//go:embed panel
var panel embed.FS
