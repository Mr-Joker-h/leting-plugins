package googlebooks

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

func TestSearchGoogleBooks(t *testing.T) {
	var gotQuery map[string]string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || !strings.Contains(r.Header.Get("User-Agent"), "LeTing/1.0.0") {
			t.Errorf("unexpected UA: %q", r.Header.Get("User-Agent"))
		}
		gotQuery = map[string]string{}
		for k := range r.URL.Query() {
			gotQuery[k] = r.URL.Query().Get(k)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"items": []any{
				map[string]any{
					"id": "abc",
					"volumeInfo": map[string]any{
						"title":       "三体",
						"authors":     []string{"刘慈欣"},
						"description": "科幻小说",
						"categories":  []string{"Fiction / Science Fiction / General"},
						"infoLink":    "https://books.google.com/books?id=abc",
						"imageLinks":  map[string]any{"thumbnail": "http://books.google.com/books/content?id=abc"},
					},
				},
			},
		})
	}))
	defer ts.Close()

	p := New(Options{Endpoint: ts.URL + "/books/v1/volumes"})
	raw, err := p.Search(context.Background(), official.CallContext{
		Client: ts.Client(), Secret: "test-key", Version: "1.0.0",
	}, "book", official.Query{Title: "三体", Author: "刘慈欣"})
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if gotQuery["key"] != "test-key" || gotQuery["printType"] != "books" ||
		!strings.Contains(gotQuery["q"], `intitle:"三体"`) || !strings.Contains(gotQuery["q"], `inauthor:"刘慈欣"`) {
		t.Fatalf("query = %+v", gotQuery)
	}
	cands, ok := raw.([]official.BookCandidate)
	if !ok || len(cands) != 1 {
		t.Fatalf("candidates = %#v", raw)
	}
	c := cands[0]
	if c.Title != "三体" || c.Author != "刘慈欣" || c.Description != "科幻小说" ||
		c.CoverURL != "https://books.google.com/books/content?id=abc" ||
		c.SourceURL != "https://books.google.com/books?id=abc" || c.Genres != "Fiction,Science Fiction,General" {
		t.Fatalf("candidate = %+v", c)
	}
}

func TestGoogleBooksWithoutKeyAndQuotaError(t *testing.T) {
	var sawKey bool
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawKey = r.URL.Query().Has("key")
		if status != http.StatusOK {
			w.WriteHeader(status)
			return
		}
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer ts.Close()
	p := New(Options{Endpoint: ts.URL})
	if _, err := p.Search(context.Background(), official.CallContext{Client: ts.Client(), Version: "1.0.0"}, "novel", official.Query{Title: "x"}); err != nil {
		t.Fatalf("search without key: %v", err)
	}
	if sawKey {
		t.Fatalf("unexpected key parameter without secret")
	}
	status = http.StatusTooManyRequests
	_, err := p.Search(context.Background(), official.CallContext{Client: ts.Client(), Version: "1.0.0"}, "book", official.Query{Title: "x"})
	if err == nil || !strings.Contains(err.Error(), "googleBooksApiKey") && !strings.Contains(err.Error(), "Google Books API Key") {
		t.Fatalf("expected quota hint, got %v", err)
	}
}
