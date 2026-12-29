package openlibrary

import (
	"encoding/json"
	"testing"

	plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
)

func TestManifestMatchesContract(t *testing.T) {
	m, err := plugin.ParseManifest(ManifestJSON)
	if err != nil {
		t.Fatalf("ParseManifest: %v", err)
	}
	if m.ID != "com.leting.metadata.openlibrary" || m.Version != "1.0.0" ||
		m.BinaryName != "leting-plugin-metadata-openlibrary" {
		t.Fatalf("unexpected manifest identity: %+v", m)
	}
	if len(m.Capabilities) != 1 || m.Capabilities[0] != "scraper" {
		t.Fatalf("capabilities = %v", m.Capabilities)
	}
	var schema struct {
		Properties map[string]map[string]any `json:"properties"`
	}
	if err := json.Unmarshal(m.ConfigSchema, &schema); err != nil {
		t.Fatalf("configSchema: %v", err)
	}
	if _, ok := schema.Properties["contactEmail"]; !ok {
		t.Fatalf("missing contactEmail property")
	}
	if _, ok := schema.Properties["proxy"]; !ok {
		t.Fatalf("missing proxy property")
	}
}
