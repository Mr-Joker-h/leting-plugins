package bangumi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

func TestBangumiSearchAndEnrichment(t *testing.T) {
	var sawAuth, sawUA string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawAuth = r.Header.Get("Authorization")
		sawUA = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/v0/search/subjects":
			if r.Method != http.MethodPost {
				t.Errorf("method = %s", r.Method)
			}
			var req map[string]any
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["keyword"] != "三体" {
				t.Errorf("keyword = %v", req["keyword"])
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"data": []any{map[string]any{
					"id": 2567698, "type": 1, "name": "三体", "name_cn": "三体",
					"summary": "小说", "images": map[string]string{"large": "https://lain.bgm.tv/pic/cover/l/abc.jpg"},
				}},
			})
		case "/v0/subjects/2567698":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"id": 2567698, "type": 1, "name": "三体", "name_cn": "三体",
				"summary": "刘慈欣科幻小说", "platform": "小说",
				"images": map[string]string{"large": "https://lain.bgm.tv/pic/cover/l/abc.jpg"},
				"infobox": []any{
					map[string]any{"key": "作者", "value": "刘慈欣"},
					map[string]any{"key": "风格", "value": "硬科幻"},
				},
				"tags": []any{
					map[string]any{"name": "科幻", "count": 100},
					map[string]any{"name": " Light Novel ", "count": 5},
				},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	p := New(Options{BaseURL: ts.URL})
	raw, err := p.Search(context.Background(), official.CallContext{
		Client: ts.Client(), Secret: "bgm-token", Version: "1.0.0",
	}, "novel", official.Query{Title: "三体"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if sawAuth != "Bearer bgm-token" || !strings.Contains(sawUA, "LeTing/1.0.0") {
		t.Fatalf("headers auth=%q ua=%q", sawAuth, sawUA)
	}
	cands, ok := raw.([]official.BookCandidate)
	if !ok || len(cands) != 1 {
		t.Fatalf("candidates = %#v", raw)
	}
	c := cands[0]
	if c.Title != "三体" || c.Author != "刘慈欣" || c.Description != "刘慈欣科幻小说" ||
		c.CoverURL != "https://lain.bgm.tv/pic/cover/l/abc.jpg" ||
		c.SourceURL != "https://bgm.tv/subject/2567698" ||
		c.Styles != "硬科幻" || !strings.Contains(c.Genres, "小说") || c.Tags != "科幻,Light Novel" {
		t.Fatalf("candidate = %+v", c)
	}
}

func TestBangumiTokenError(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer ts.Close()
	p := New(Options{BaseURL: ts.URL})
	_, err := p.Search(context.Background(), official.CallContext{Client: ts.Client(), Version: "1.0.0"}, "book", official.Query{Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "bangumiAccessToken") {
		t.Fatalf("expected token hint, got %v", err)
	}
}
