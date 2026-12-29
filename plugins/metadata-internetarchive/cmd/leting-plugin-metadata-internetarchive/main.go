// Command leting-plugin-metadata-internetarchive runs the Internet Archive
// official metadata source plugin.
package main

import (
	"os"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
	internetarchive "github.com/Mr-Joker-h/leting-plugins/plugins/metadata-internetarchive"
)

func main() {
	os.Exit(official.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, official.Options{
		PluginID:      "com.leting.metadata.internetarchive",
		PluginVersion: "1.0.0",
		ManifestJSON:  internetarchive.ManifestJSON,
		Provider:      internetarchive.New(internetarchive.Options{}),
		HasContact:    true,
	}))
}
