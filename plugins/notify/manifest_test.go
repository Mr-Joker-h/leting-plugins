package letingpluginnotify

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Mr-Joker-h/leting-plugins/plugins/notify/pluginapi"
)

func TestManifestMatchesContract(t *testing.T) {
	fileData, err := os.ReadFile("manifest.json")
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	if string(fileData) != string(ManifestJSON) {
		t.Fatalf("embedded manifest differs from manifest.json")
	}
	var m struct {
		SchemaVersion int      `json:"schemaVersion"`
		ID            string   `json:"id"`
		Name          string   `json:"name"`
		Version       string   `json:"version"`
		APIVersion    int      `json:"apiVersion"`
		BinaryName    string   `json:"binaryName"`
		MinHost       string   `json:"minHostVersion"`
		Capabilities  []string `json:"capabilities"`
		Provides      []string `json:"provides"`
		Events        struct {
			Subscribe []string `json:"subscribe"`
		} `json:"events"`
		Permissions []string `json:"permissions"`
		Config      struct {
			Properties map[string]struct {
				Format  string   `json:"format"`
				Enum    []string `json:"enum"`
				Default any      `json:"default"`
			} `json:"properties"`
		} `json:"configSchema"`
		UI struct {
			Slots []struct {
				Slot string `json:"slot"`
				Type string `json:"type"`
			} `json:"slots"`
			Pages []struct {
				Entry string `json:"entry"`
			} `json:"pages"`
		} `json:"ui"`
	}
	if err := json.Unmarshal(fileData, &m); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	if m.SchemaVersion != 1 || m.ID != pluginapi.PluginID || m.Version != pluginapi.PluginVersion ||
		m.APIVersion != pluginapi.ProtocolVersion || m.BinaryName != pluginapi.BinaryName ||
		m.MinHost != pluginapi.MinHostVersion {
		t.Fatalf("unexpected manifest identity: %+v", m)
	}
	if m.MinHost != "0.19.0" {
		t.Fatalf("minHostVersion = %q", m.MinHost)
	}
	if len(m.Capabilities) != 1 || m.Capabilities[0] != "notify" {
		t.Fatalf("capabilities = %+v", m.Capabilities)
	}
	if len(m.Provides) != 1 || m.Provides[0] != "notify.channels" {
		t.Fatalf("provides = %+v", m.Provides)
	}
	if len(m.Events.Subscribe) != 1 || m.Events.Subscribe[0] != pluginapi.EventNotificationCreated {
		t.Fatalf("events = %+v", m.Events)
	}
	perms := strings.Join(m.Permissions, ",")
	if perms != "config.own,ui.serve" {
		t.Fatalf("permissions = %q", perms)
	}
	token, ok := m.Config.Properties["telegramBotToken"]
	if !ok || token.Format != "secret" {
		t.Fatalf("telegramBotToken must be a secret property")
	}
	if _, ok := m.Config.Properties["telegramChatId"]; !ok {
		t.Fatalf("telegramChatId missing")
	}
	channel := m.Config.Properties["channel"]
	if len(channel.Enum) < 7 || channel.Default != "telegram" {
		t.Fatalf("channel enum = %+v", channel.Enum)
	}
	for _, shared := range []string{"recipientScope", "notifyKinds", "siteUrl"} {
		if _, ok := m.Config.Properties[shared]; ok {
			t.Fatalf("shared setting %q must live in the host notification center, not plugin config", shared)
		}
	}
	if len(m.UI.Slots) != 2 {
		t.Fatalf("expected 2 admin settings tabs, got %d", len(m.UI.Slots))
	}
	for _, slot := range m.UI.Slots {
		if slot.Slot != "admin.settings.tab" {
			t.Fatalf("unexpected slot %q", slot.Slot)
		}
	}
	if len(m.UI.Pages) != 1 || m.UI.Pages[0].Entry != "web/status/index.html" {
		t.Fatalf("unexpected pages: %+v", m.UI.Pages)
	}
}

func TestIconAndStatusPageAssetsExist(t *testing.T) {
	icon, err := os.ReadFile("web/icon.svg")
	if err != nil {
		t.Fatalf("read icon: %v", err)
	}
	if !strings.HasPrefix(strings.TrimSpace(string(icon)), "<svg") {
		t.Fatalf("icon.svg is not an SVG")
	}
	if _, err := os.Stat("web/status/index.html"); err != nil {
		t.Fatalf("status page missing: %v", err)
	}
}
