// Command leting-plugin-metadata-googlebooks runs the Google Books official
// metadata source plugin.
package main

import (
	"os"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
	googlebooks "github.com/Mr-Joker-h/leting-plugins/plugins/metadata-googlebooks"
)

func main() {
	os.Exit(official.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, official.Options{
		PluginID:      "com.leting.metadata.googlebooks",
		PluginVersion: "1.0.0",
		ManifestJSON:  googlebooks.ManifestJSON,
		Provider:      googlebooks.New(googlebooks.Options{}),
		SecretField:   "googleBooksApiKey",
		SecretLabel:   "Google Books API Key",
	}))
}
