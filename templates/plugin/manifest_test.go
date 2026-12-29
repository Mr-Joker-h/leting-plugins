package letingplugintemplate

import (
	"testing"

	plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
)

func TestManifestMatchesContract(t *testing.T) {
	m, err := plugin.ParseManifest(ManifestJSON)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.ID != "com.example.template" || m.Version != "1.0.0" || m.BinaryName != "leting-plugin-template" {
		t.Fatalf("unexpected manifest identity: %+v", m)
	}
}
