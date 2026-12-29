// Command leting-plugin-metadata-wikidata runs the Wikidata official personal
// metadata source plugin.
package main

import (
	"os"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
	wikidata "github.com/Mr-Joker-h/leting-plugins/plugins/metadata-wikidata"
)

func main() {
	os.Exit(official.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, official.Options{
		PluginID:      "com.leting.metadata.wikidata",
		PluginVersion: "1.0.0",
		ManifestJSON:  wikidata.ManifestJSON,
		Provider:      wikidata.New(wikidata.Options{}),
		HasContact:    true,
	}))
}
