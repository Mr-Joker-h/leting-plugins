// Command leting-plugin-metadata-bangumi runs the Bangumi official metadata
// source plugin.
package main

import (
	"os"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
	bangumi "github.com/Mr-Joker-h/leting-plugins/plugins/metadata-bangumi"
)

func main() {
	os.Exit(official.Run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, official.Options{
		PluginID:      "com.leting.metadata.bangumi",
		PluginVersion: "1.0.0",
		ManifestJSON:  bangumi.ManifestJSON,
		Provider:      bangumi.New(bangumi.Options{}),
		SecretField:   "bangumiAccessToken",
		SecretLabel:   "Bangumi 访问令牌",
	}))
}
