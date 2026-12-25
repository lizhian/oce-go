//go:build !oce_admin

package api

import "embed"

const panelDir = "panel"

//go:embed panel
var panel embed.FS
