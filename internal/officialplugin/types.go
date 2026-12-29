// Package officialplugin implements the shared runtime for first-party
// metadata scraper plugins that only call documented official APIs.
package officialplugin

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Query is the scraper.candidates.search query payload sent by the host.
type Query struct {
	ID          int64  `json:"id"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Narrator    string `json:"narrator"`
	Description string `json:"description"`
	Name        string `json:"name"`
	Query       string `json:"query"`
}

// BookCandidate is one normalized book/novel metadata suggestion.
type BookCandidate struct {
	Provider    string `json:"provider"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Narrator    string `json:"narrator"`
	Description string `json:"description"`
	CoverURL    string `json:"coverUrl"`
	SourceURL   string `json:"sourceUrl"`
	Genres      string `json:"genres"`
	Styles      string `json:"styles"`
	Tags        string `json:"tags"`
}

// PersonCandidate is one normalized author/narrator metadata suggestion.
type PersonCandidate struct {
	Provider  string `json:"provider"`
	Name      string `json:"name"`
	Bio       string `json:"bio"`
	AvatarURL string `json:"avatarUrl"`
	SourceURL string `json:"sourceUrl"`
}

// CallContext carries runtime configuration into a provider search.
type CallContext struct {
	Client       *http.Client
	Secret       string
	ContactEmail string
	Version      string
}

// Provider is one official metadata source backed by a single provider ID.
type Provider interface {
	ID() string
	Label() string
	Kinds() []string
	// Search returns either []BookCandidate (book/novel) or []PersonCandidate
	// (author/narrator). Errors must be safe to show to administrators and must
	// never contain secrets or raw request URLs with query credentials.
	Search(ctx context.Context, cc CallContext, kind string, q Query) (any, error)
}

// ProviderDescriptor is one entry of scraper.providers.list.
type ProviderDescriptor struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Kinds []string `json:"kinds"`
}

type searchParams struct {
	Kind      string   `json:"kind"`
	Providers []string `json:"providers"`
	Query     Query    `json:"query"`
}

type providerResult struct {
	Provider   string `json:"provider"`
	Label      string `json:"label"`
	Candidates any    `json:"candidates"`
	Error      string `json:"error"`
	Note       string `json:"note"`
}

// UserAgent builds an identifiable User-Agent for official API requests.
func UserAgent(version, product, contact string) string {
	v := strings.TrimSpace(version)
	if v == "" {
		v = "dev"
	}
	ua := "LeTing/" + v + " (" + product + " metadata plugin; https://github.com/Mr-Joker-h/leting-plugins"
	if c := strings.TrimSpace(contact); c != "" {
		ua += "; contact: " + c
	}
	return ua + ")"
}

var fieldSplitPattern = regexp.MustCompile(`[,，、;；\r\n]+`)

// NormalizeList canonicalizes classification-style fields into a comma
// separated, de-duplicated string with bounded item count and length.
func NormalizeList(values ...string) string {
	out := make([]string, 0, len(values))
	seen := make(map[string]bool)
	add := func(raw string) {
		if len(out) >= 30 {
			return
		}
		item := strings.Join(strings.Fields(strings.TrimSpace(raw)), " ")
		if item == "" {
			return
		}
		item = Truncate(item, 40)
		key := strings.ToLower(item)
		if seen[key] {
			return
		}
		seen[key] = true
		out = append(out, item)
	}
	for _, value := range values {
		for _, part := range fieldSplitPattern.Split(value, -1) {
			add(part)
		}
	}
	return strings.Join(out, ",")
}

// Truncate limits s to max runes.
func Truncate(s string, max int) string {
	if max <= 0 || utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// NormalizeURL accepts only absolute http(s) URLs (or protocol-relative URLs,
// upgraded to https) with a host.
func NormalizeURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		raw = "https:" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return raw
}
