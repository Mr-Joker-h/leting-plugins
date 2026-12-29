// Package letingplugintemplate embeds the template manifest for GET /v1/manifest.
package letingplugintemplate

import _ "embed"

// ManifestJSON is the exact manifest.json packaged with the plugin.
//
//go:embed manifest.json
var ManifestJSON []byte
