package wikidata

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

func TestWikidataPersonSearch(t *testing.T) {
	var sawUA string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUA = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/w/api.php":
			switch r.URL.Query().Get("action") {
			case "wbsearchentities":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"search": []any{
						map[string]any{"id": "Q999", "label": "三体", "description": "小说"},
						map[string]any{"id": "Q42", "label": "刘慈欣", "description": "中国科幻作家"},
					},
				})
			case "wbgetentities":
				if r.URL.Query().Get("ids") != "Q999|Q42" {
					t.Errorf("ids = %s", r.URL.Query().Get("ids"))
				}
				_ = json.NewEncoder(w).Encode(map[string]any{
					"entities": map[string]any{
						"Q999": map[string]any{
							"id":           "Q999",
							"labels":       map[string]any{"zh": map[string]any{"value": "三体"}},
							"descriptions": map[string]any{"zh": map[string]any{"value": "小说"}},
							"claims":       map[string]any{"P31": []any{map[string]any{"mainsnak": map[string]any{"datavalue": map[string]any{"value": map[string]any{"id": "Q571"}}}}}},
						},
						"Q42": map[string]any{
							"id":           "Q42",
							"labels":       map[string]any{"zh": map[string]any{"value": "刘慈欣"}, "en": map[string]any{"value": "Liu Cixin"}},
							"descriptions": map[string]any{"zh": map[string]any{"value": "中国科幻作家"}},
							"sitelinks":    map[string]any{"zhwiki": map[string]any{"site": "zhwiki", "title": "刘慈欣"}},
							"claims":       map[string]any{"P31": []any{map[string]any{"mainsnak": map[string]any{"datavalue": map[string]any{"value": map[string]any{"id": "Q5"}}}}}},
						},
					},
				})
			default:
				http.NotFound(w, r)
			}
		case "/api/rest_v1/page/summary/刘慈欣":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"extract":      "刘慈欣，中国科幻作家。",
				"thumbnail":    map[string]any{"source": "https://upload.wikimedia.org/thumb.jpg"},
				"content_urls": map[string]any{"desktop": map[string]any{"page": "https://zh.wikipedia.org/wiki/刘慈欣"}},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	p := New(Options{WikidataBase: ts.URL, WikipediaBase: ts.URL})
	raw, err := p.Search(context.Background(), official.CallContext{
		Client: ts.Client(), ContactEmail: "contact@example.com", Version: "1.0.0",
	}, "author", official.Query{Name: "刘慈欣"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !strings.Contains(sawUA, "LeTing/1.0.0") || !strings.Contains(sawUA, "contact@example.com") {
		t.Fatalf("UA = %q", sawUA)
	}
	cands, ok := raw.([]official.PersonCandidate)
	if !ok || len(cands) != 2 {
		t.Fatalf("candidates = %#v", raw)
	}
	// Human (Q5) is ranked first.
	first := cands[0]
	if first.Name != "刘慈欣" || first.Bio != "刘慈欣，中国科幻作家。" ||
		first.AvatarURL != "https://upload.wikimedia.org/thumb.jpg" ||
		first.SourceURL != "https://zh.wikipedia.org/wiki/刘慈欣" {
		t.Fatalf("first candidate = %+v", first)
	}
	second := cands[1]
	if second.Name != "三体" || second.Bio != "小说" || second.SourceURL != "https://www.wikidata.org/wiki/Q999" {
		t.Fatalf("second candidate = %+v", second)
	}
}

func TestWikidataRateLimit(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer ts.Close()
	p := New(Options{WikidataBase: ts.URL})
	_, err := p.Search(context.Background(), official.CallContext{Client: ts.Client(), Version: "1.0.0"}, "author", official.Query{Name: "x"})
	if err == nil || !strings.Contains(err.Error(), "稍后重试") {
		t.Fatalf("expected rate limit error, got %v", err)
	}
}
