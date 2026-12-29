package officialplugin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeProvider struct {
	kind   string
	fail   error
	book   []BookCandidate
	person []PersonCandidate
}

func (f *fakeProvider) ID() string      { return "example" }
func (f *fakeProvider) Label() string   { return "Example" }
func (f *fakeProvider) Kinds() []string { return []string{f.kind} }
func (f *fakeProvider) Search(_ context.Context, _ CallContext, kind string, _ Query) (any, error) {
	if f.fail != nil {
		return nil, f.fail
	}
	if kind == "author" || kind == "narrator" {
		return f.person, nil
	}
	return f.book, nil
}

func newTestServer(t *testing.T, provider Provider, secretField string) (*Server, *httptest.Server) {
	t.Helper()
	srv, err := NewServer(Options{
		PluginID:      "com.leting.metadata.example",
		PluginVersion: "1.0.0",
		ManifestJSON:  []byte(`{"id":"com.leting.metadata.example"}`),
		Provider:      provider,
		SecretField:   secretField,
		SecretLabel:   "Example API Key",
		HasContact:    true,
		Token:         "test-token",
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts
}

func doPluginRequest(t *testing.T, method, url string, body any, token string) (*http.Response, []byte) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		switch v := body.(type) {
		case string:
			reader = strings.NewReader(v)
		default:
			data, err := json.Marshal(v)
			if err != nil {
				t.Fatalf("marshal: %v", err)
			}
			reader = bytes.NewReader(data)
		}
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	return resp, data
}

func TestProtocolBasics(t *testing.T) {
	_, ts := newTestServer(t, &fakeProvider{kind: "book"}, "exampleApiKey")

	resp, _ := doPluginRequest(t, http.MethodGet, ts.URL+"/v1/health", nil, "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("missing token status = %d", resp.StatusCode)
	}
	resp, body := doPluginRequest(t, http.MethodGet, ts.URL+"/v1/health", nil, "test-token")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"status":"ok"`) {
		t.Fatalf("health status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doPluginRequest(t, http.MethodGet, ts.URL+"/v1/manifest", nil, "test-token")
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), "com.leting.metadata.example") {
		t.Fatalf("manifest status=%d body=%s", resp.StatusCode, body)
	}
	resp, body = doPluginRequest(t, http.MethodGet, ts.URL+"/unknown", nil, "test-token")
	if resp.StatusCode != http.StatusNotFound || !strings.Contains(string(body), "not_found") {
		t.Fatalf("unknown status=%d body=%s", resp.StatusCode, body)
	}
}

func TestConfigValidationAndSecretMasking(t *testing.T) {
	_, ts := newTestServer(t, &fakeProvider{kind: "book"}, "exampleApiKey")
	put := func(values map[string]any) (*http.Response, []byte) {
		return doPluginRequest(t, http.MethodPut, ts.URL+"/v1/config", map[string]any{"values": values}, "test-token")
	}
	resp, body := put(map[string]any{
		"exampleApiKey":  "secret-key-1234",
		"contactEmail":   "dev@example.com",
		"proxy":          "http://127.0.0.1:7890",
		"timeoutSeconds": 15,
	})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("config put status=%d body=%s", resp.StatusCode, body)
	}
	if strings.Contains(string(body), "secret-key-1234") {
		t.Fatalf("config response leaked secret: %s", body)
	}
	var view struct {
		Values  map[string]any `json:"values"`
		Secrets map[string]struct {
			Set   bool   `json:"set"`
			Last4 string `json:"last4"`
		} `json:"secrets"`
	}
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("decode config: %v", err)
	}
	if !view.Secrets["exampleApiKey"].Set || view.Secrets["exampleApiKey"].Last4 != "1234" {
		t.Fatalf("secret status wrong: %+v", view.Secrets)
	}
	if view.Values["timeoutSeconds"].(float64) != 15 || view.Values["contactEmail"] != "dev@example.com" {
		t.Fatalf("values wrong: %+v", view.Values)
	}

	// Empty secret input keeps the current value.
	resp, body = put(map[string]any{"exampleApiKey": ""})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("empty secret status=%d body=%s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &view); err != nil || !view.Secrets["exampleApiKey"].Set {
		t.Fatalf("empty secret should keep existing: %s", body)
	}
	// Explicit null clears.
	resp, body = put(map[string]any{"exampleApiKey": nil})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("null clear status=%d body=%s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &view); err != nil || view.Secrets["exampleApiKey"].Set {
		t.Fatalf("null should clear secret: %s", body)
	}

	// Full host push (timeoutSeconds present) replaces the snapshot, clearing
	// omitted secrets and proxy.
	_, _ = put(map[string]any{"exampleApiKey": "secret-key-9999", "proxy": "http://127.0.0.1:7890", "timeoutSeconds": 10})
	resp, body = put(map[string]any{"timeoutSeconds": 12})
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("full push status=%d body=%s", resp.StatusCode, body)
	}
	if err := json.Unmarshal(body, &view); err != nil {
		t.Fatalf("decode full push: %v", err)
	}
	if view.Secrets["exampleApiKey"].Set || view.Values["proxy"] != "" || view.Values["timeoutSeconds"].(float64) != 12 {
		t.Fatalf("full push did not reset config: %s", body)
	}

	for name, values := range map[string]map[string]any{
		"timeout": {"timeoutSeconds": 0},
		"proxy":   {"proxy": "ftp://example.com"},
		"unknown": {"foo": "bar"},
		"secret":  {"exampleApiKey": "bad key"},
		"contact": {"contactEmail": "a\nb"},
		"type":    {"timeoutSeconds": "abc"},
	} {
		resp, body = put(values)
		if resp.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(body), "validation_failed") {
			t.Errorf("%s: expected 422, got %d %s", name, resp.StatusCode, body)
		}
	}
}

func TestRPCProvidersAndCandidates(t *testing.T) {
	provider := &fakeProvider{
		kind: "book",
		book: []BookCandidate{
			{Title: " 三体 ", Author: "刘慈欣", CoverURL: "javascript:alert(1)", SourceURL: "//example.com/b", Description: strings.Repeat("x", 5000)},
			{Title: "三体", SourceURL: "https://example.com/b"},
			{Title: "  "},
		},
	}
	_, ts := newTestServer(t, provider, "exampleApiKey")

	rpc := func(params map[string]any) map[string]any {
		resp, body := doPluginRequest(t, http.MethodPost, ts.URL+"/v1/rpc", map[string]any{
			"method": "scraper.candidates.search",
			"params": params,
		}, "test-token")
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("rpc status=%d body=%s", resp.StatusCode, body)
		}
		var out struct {
			OK     bool           `json:"ok"`
			Result map[string]any `json:"result"`
			Error  map[string]any `json:"error"`
		}
		if err := json.Unmarshal(body, &out); err != nil {
			t.Fatalf("decode rpc: %v body=%s", err, body)
		}
		if !out.OK {
			return map[string]any{"rpcError": out.Error}
		}
		return out.Result
	}

	result := rpc(map[string]any{"kind": "book", "providers": []string{"example"}, "query": map[string]any{"title": "三体"}})
	results := result["results"].([]any)
	if len(results) != 1 {
		t.Fatalf("results = %+v", results)
	}
	first := results[0].(map[string]any)
	cands := first["candidates"].([]any)
	if len(cands) != 1 {
		t.Fatalf("expected 1 normalized candidate, got %+v", cands)
	}
	c := cands[0].(map[string]any)
	if c["title"] != "三体" || c["provider"] != "example" || c["coverUrl"] != "" || c["sourceUrl"] != "https://example.com/b" {
		t.Fatalf("normalized candidate = %+v", c)
	}
	if len([]rune(c["description"].(string))) != 4000 {
		t.Fatalf("description not truncated: %d", len([]rune(c["description"].(string))))
	}

	// Other provider IDs are not answered.
	result = rpc(map[string]any{"kind": "book", "providers": []string{"other"}, "query": map[string]any{"title": "x"}})
	if len(result["results"].([]any)) != 0 {
		t.Fatalf("other provider should yield empty results: %+v", result)
	}

	// Unsupported kind returns per-provider error, not RPC failure.
	result = rpc(map[string]any{"kind": "author", "providers": []string{"example"}, "query": map[string]any{"name": "x"}})
	first = result["results"].([]any)[0].(map[string]any)
	if first["error"] != "该平台不支持此类型" {
		t.Fatalf("unsupported kind error = %+v", first)
	}
	if _, ok := first["candidates"].([]any); !ok {
		t.Fatalf("candidates must be an array: %+v", first)
	}

	// Provider errors are sanitized and never leak the configured secret.
	_, _ = doPluginRequest(t, http.MethodPut, ts.URL+"/v1/config", map[string]any{
		"values": map[string]any{"exampleApiKey": "super-secret-token", "timeoutSeconds": 10},
	}, "test-token")
	provider.fail = errors.New("upstream failed with super-secret-token")
	result = rpc(map[string]any{"kind": "book", "providers": []string{"example"}, "query": map[string]any{"title": "x"}})
	first = result["results"].([]any)[0].(map[string]any)
	if strings.Contains(first["error"].(string), "super-secret-token") || !strings.Contains(first["error"].(string), "已隐藏") {
		t.Fatalf("error not sanitized: %+v", first)
	}
}

func TestProvidersList(t *testing.T) {
	_, ts := newTestServer(t, &fakeProvider{kind: "author", person: []PersonCandidate{{Name: "作者"}}}, "")
	_, body := doPluginRequest(t, http.MethodPost, ts.URL+"/v1/rpc", map[string]any{"method": "scraper.providers.list"}, "test-token")
	var out struct {
		OK     bool `json:"ok"`
		Result struct {
			Providers []ProviderDescriptor `json:"providers"`
		} `json:"result"`
	}
	if err := json.Unmarshal(body, &out); err != nil || !out.OK || len(out.Result.Providers) != 1 {
		t.Fatalf("providers.list body=%s err=%v", body, err)
	}
	if out.Result.Providers[0].ID != "example" || out.Result.Providers[0].Kinds[0] != "author" {
		t.Fatalf("provider descriptor = %+v", out.Result.Providers[0])
	}
}
