// Command leting-plugin-metadata-openlibrary runs the Open Library official
// metadata source plugin.
package main

import (
	"os"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
	openlibrary "github.com/Mr-Joker-h/leting-plugins/plugins/metadata-openlibrary"
)

func main() {
	os.Exit(official.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, official.Options{
		PluginID:      "com.leting.metadata.openlibrary",
		PluginVersion: "1.0.0",
		ManifestJSON:  openlibrary.ManifestJSON,
		Provider:      openlibrary.New(openlibrary.Options{}),
		HasContact:    true,
	}))
}
