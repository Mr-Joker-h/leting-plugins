package plugin

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListenAddrValidation(t *testing.T) {
	for _, ok := range []string{"127.0.0.1:0", "127.0.0.1:18080", "[::1]:0", "localhost:0"} {
		if err := ValidateListenAddr(ok); err != nil {
			t.Errorf("ValidateListenAddr(%q) = %v, want nil", ok, err)
		}
	}
	for _, bad := range []string{":18080", "0.0.0.0:8080", "192.168.1.10:80", "", "127.0.0.1"} {
		if err := ValidateListenAddr(bad); err == nil {
			t.Errorf("ValidateListenAddr(%q) = nil, want error", bad)
		}
	}
}

func TestReadyLineAndToken(t *testing.T) {
	var buf bytes.Buffer
	if err := WriteReadyLine(&buf, "com.example.demo", "1.0.0", 12345); err != nil {
		t.Fatal(err)
	}
	var ready ReadyLine
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &ready); err != nil {
		t.Fatal(err)
	}
	if ready.Type != "ready" || ready.Protocol != ProtocolVersion || ready.ID != "com.example.demo" || ready.Version != "1.0.0" || ready.Port != 12345 {
		t.Fatalf("unexpected ready line: %+v", ready)
	}
	if !TokenEqual("abc", "abc") || TokenEqual("abc", "abd") || TokenEqual("", "") {
		t.Fatal("TokenEqual mismatch")
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("Authorization", "Bearer secret")
	if BearerToken(req) != "secret" {
		t.Fatal("BearerToken failed")
	}
	rec := httptest.NewRecorder()
	if RequireBearer(rec, req, "other") || rec.Code != http.StatusUnauthorized {
		t.Fatal("RequireBearer should reject mismatched token")
	}
}

func TestParseManifest(t *testing.T) {
	valid := []byte(`{
		"schemaVersion": 1,
		"id": "com.example.demo",
		"name": "Demo",
		"version": "1.0.0",
		"apiVersion": 1,
		"minHostVersion": "0.1.1",
		"binaryName": "leting-plugin-demo",
		"capabilities": ["scraper"],
		"permissions": ["config.own", "ui.serve"],
		"ui": {"slots": [{"slot": "admin.settings.tab", "id": "demo", "title": "Demo", "type": "iframe", "page": "demo/index.html", "authz": "admin"}], "pages": [{"id": "demo", "title": "Demo", "entry": "web/demo/index.html"}]}
	}`)
	m, err := ParseManifest(valid)
	if err != nil {
		t.Fatalf("ParseManifest(valid) = %v", err)
	}
	if m.ID != "com.example.demo" {
		t.Fatalf("id = %q", m.ID)
	}
	if _, err := ParseManifest([]byte(strings.Replace(string(valid), `"schemaVersion": 1`, `"schemaVersion": 2`, 1))); err == nil {
		t.Fatal("expected schemaVersion error")
	}
	if _, err := ParseManifest([]byte(strings.Replace(string(valid), `"config.own"`, `"config.own", "root.everything"`, 1))); err == nil {
		t.Fatal("expected unknown permission error")
	}
	if _, err := ParseManifest([]byte(strings.Replace(string(valid), `"binaryName"`, `"unknownField": 1, "binaryName"`, 1))); err == nil {
		t.Fatal("expected unknown field error")
	}
}
