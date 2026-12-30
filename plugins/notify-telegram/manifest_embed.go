// Package letingpluginnotify exposes repository-root assets embedded into the
// plugin binary.
package letingpluginnotify

import _ "embed"

// ManifestJSON is the embedded manifest.json served at GET /v1/manifest.
//
//go:embed manifest.json
var ManifestJSON []byte
