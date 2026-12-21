// Package citytop embeds the templates, static assets and SQL migrations
// so the whole catalog ships as a single binary.
package citytop

import "embed"

//go:embed web/templates web/static migrations
var Assets embed.FS
