// Package bangumi embeds the Bangumi metadata plugin manifest and implements
// its official API provider.
package bangumi

import _ "embed"

// ManifestJSON is the exact manifest.json packaged with the plugin.
//
//go:embed manifest.json
var ManifestJSON []byte
