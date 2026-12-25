//go:build oce_admin

package api

import "embed"

const panelDir = "official"

//go:embed official/index.html official/assets
var panel embed.FS
