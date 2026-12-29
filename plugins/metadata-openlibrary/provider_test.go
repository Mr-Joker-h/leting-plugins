package openlibrary

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

func TestOpenLibraryBookAndAuthorSearch(t *testing.T) {
	var sawUA string
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sawUA = r.Header.Get("User-Agent")
		switch r.URL.Path {
		case "/search.json":
			if r.URL.Query().Get("title") != "三体" || r.URL.Query().Get("author") != "刘慈欣" {
				t.Errorf("unexpected search params: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"docs": []any{
					map[string]any{
						"key": "/works/OL1W", "title": "三体", "author_name": []string{"刘慈欣"},
						"subject": []string{"Science fiction"}, "cover_i": 123, "first_publish_year": 2007,
					},
				},
			})
		case "/works/OL1W.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"description": map[string]any{"type": "/type/text", "value": "地球往事第一部"},
				"subjects":    []string{"Science fiction", "Chinese fiction"},
			})
		case "/search/authors.json":
			if r.URL.Query().Get("q") != "刘慈欣" {
				t.Errorf("unexpected author q: %s", r.URL.RawQuery)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"docs": []any{map[string]any{"key": "OL1A", "name": "Liu Cixin"}},
			})
		case "/authors/OL1A.json":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"key": "OL1A", "name": "刘慈欣", "bio": map[string]any{"value": "中国科幻作家"},
				"photos": []int{42},
			})
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()

	p := New(Options{BaseURL: ts.URL, CoversBase: ts.URL + "/covers"})
	cc := official.CallContext{Client: ts.Client(), ContactEmail: "dev@example.com", Version: "1.0.0"}

	raw, err := p.Search(context.Background(), cc, "book", official.Query{Title: "三体", Author: "刘慈欣"})
	if err != nil {
		t.Fatalf("book search: %v", err)
	}
	books, ok := raw.([]official.BookCandidate)
	if !ok || len(books) != 1 {
		t.Fatalf("book candidates = %#v", raw)
	}
	b := books[0]
	if b.Title != "三体" || b.Author != "刘慈欣" || b.Description != "地球往事第一部" ||
		b.CoverURL != ts.URL+"/covers/b/id/123-L.jpg" || b.SourceURL != ts.URL+"/works/OL1W" ||
		b.Tags != "Science fiction,Chinese fiction" {
		t.Fatalf("book candidate = %+v", b)
	}
	if !strings.Contains(sawUA, "dev@example.com") || !strings.Contains(sawUA, "LeTing/1.0.0") {
		t.Fatalf("UA = %q", sawUA)
	}

	raw, err = p.Search(context.Background(), cc, "author", official.Query{Name: "刘慈欣"})
	if err != nil {
		t.Fatalf("author search: %v", err)
	}
	people, ok := raw.([]official.PersonCandidate)
	if !ok || len(people) != 1 {
		t.Fatalf("author candidates = %#v", raw)
	}
	a := people[0]
	if a.Name != "刘慈欣" || a.Bio != "中国科幻作家" ||
		a.AvatarURL != ts.URL+"/covers/a/id/42-L.jpg" || a.SourceURL != ts.URL+"/authors/OL1A" {
		t.Fatalf("author candidate = %+v", a)
	}
}

func TestOpenLibraryRateLimitError(t *testing.T) {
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
