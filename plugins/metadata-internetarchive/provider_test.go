package internetarchive

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

func TestInternetArchiveSearch(t *testing.T) {
	var gotQuery string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQuery = r.URL.RawQuery
		_ = json.NewEncoder(w).Encode(map[string]any{
			"response": map[string]any{
				"docs": []any{
					map[string]any{
						"identifier":  "three-body-archive",
						"title":       "三体",
						"creator":     []string{"刘慈欣", "刘宇昆"},
						"description": []string{"<p>科幻小说 <b>地球往事</b></p>"},
						"subject":     []string{"Science Fiction", "Chinese literature"},
						"mediatype":   "texts",
					},
				},
			},
		})
	}))
	defer ts.Close()

	p := New(Options{BaseURL: ts.URL})
	raw, err := p.Search(context.Background(), official.CallContext{
		Client: ts.Client(), ContactEmail: "contact@example.com", Version: "1.0.0",
	}, "book", official.Query{Title: "三体", Author: "刘慈欣"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !strings.Contains(gotQuery, "advancedsearch.php") && !strings.Contains(gotQuery, "q=") {
		t.Fatalf("query = %s", gotQuery)
	}
	if !strings.Contains(gotQuery, "fl%5B%5D=identifier") || !strings.Contains(gotQuery, "output=json") {
		t.Fatalf("missing fields/output in query: %s", gotQuery)
	}
	cands, ok := raw.([]official.BookCandidate)
	if !ok || len(cands) != 1 {
		t.Fatalf("candidates = %#v", raw)
	}
	c := cands[0]
	if c.Title != "三体" || c.Author != "刘慈欣、刘宇昆" || c.Description != "科幻小说 地球往事" ||
		c.CoverURL != ts.URL+"/services/img/three-body-archive" ||
		c.SourceURL != ts.URL+"/details/three-body-archive" ||
		c.Tags != "Science Fiction,Chinese literature" {
		t.Fatalf("candidate = %+v", c)
	}
}

func TestInternetArchiveQuerySyntax(t *testing.T) {
	var gotQ string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotQ = r.URL.Query().Get("q")
		_, _ = w.Write([]byte(`{"response":{"docs":[]}}`))
	}))
	defer ts.Close()
	p := New(Options{BaseURL: ts.URL})
	_, err := p.Search(context.Background(), official.CallContext{Client: ts.Client(), Version: "1.0.0"}, "novel", official.Query{Title: `三体 "黑暗森林"`, Author: "刘慈欣"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if !strings.Contains(gotQ, `title:("三体 黑暗森林")`) || !strings.Contains(gotQ, `creator:("刘慈欣")`) ||
		!strings.Contains(gotQ, "mediatype:(texts OR audio)") {
		t.Fatalf("q = %q", gotQ)
	}
}

func TestInternetArchiveRateLimit(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer ts.Close()
	p := New(Options{BaseURL: ts.URL})
	_, err := p.Search(context.Background(), official.CallContext{Client: ts.Client(), Version: "1.0.0"}, "book", official.Query{Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "稍后重试") {
		t.Fatalf("expected rate limit error, got %v", err)
	}
}
