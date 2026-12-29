// Package googlebooks embeds the Google Books metadata plugin manifest and
// implements its official API provider.
package googlebooks

import _ "embed"

// ManifestJSON is the exact manifest.json packaged with the plugin.
//
//go:embed manifest.json
var ManifestJSON []byte
