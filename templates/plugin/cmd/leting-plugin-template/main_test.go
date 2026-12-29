package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
)

func TestHandlerContract(t *testing.T) {
	st := &state{greeting: defaultGreeting, started: time.Now()}
	handler := buildHandler("test-token", st, nil)

	do := func(method, path, token string, body string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}

	if rec := do(http.MethodGet, "/v1/health", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated health status = %d, want 401", rec.Code)
	}
	if rec := do(http.MethodGet, "/v1/health", "test-token", ""); rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
	rec := do(http.MethodPut, "/v1/config", "test-token", `{"values":{"greeting":"Hi"}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("config PUT status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if st.getGreeting() != "Hi" {
		t.Fatalf("greeting = %q, want Hi", st.getGreeting())
	}
	rec = do(http.MethodPost, "/v1/rpc", "test-token", `{"method":"template.ping"}`)
	var rpc plugin.RPCResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &rpc); err != nil || !rpc.OK {
		t.Fatalf("rpc response invalid: %s", rec.Body.String())
	}
	rec = do(http.MethodGet, "/plugin/hello", "test-token", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("proxy route status = %d", rec.Code)
	}
}
