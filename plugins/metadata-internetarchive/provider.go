package internetarchive

import (
	"context"
	"encoding/json"
	"errors"
	"html"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

const defaultBaseURL = "https://archive.org"

// Options configures the provider. BaseURL defaults to the official Internet
// Archive host and is only overridden in tests.
type Options struct {
	BaseURL string
}

// Provider implements the Internet Archive metadata source.
type Provider struct {
	baseURL string
}

// New builds a provider.
func New(opts Options) *Provider {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = defaultBaseURL
	}
	return &Provider{baseURL: base}
}

func (p *Provider) ID() string      { return "internetarchive" }
func (p *Provider) Label() string   { return "Internet Archive" }
func (p *Provider) Kinds() []string { return []string{"book", "novel"} }

type searchResponse struct {
	Response struct {
		Docs []doc `json:"docs"`
	} `json:"response"`
}

type doc struct {
	Identifier  string       `json:"identifier"`
	Title       flexibleText `json:"title"`
	Creator     flexibleText `json:"creator"`
	Description flexibleText `json:"description"`
	Subject     flexibleText `json:"subject"`
	Language    flexibleText `json:"language"`
	Mediatype   flexibleText `json:"mediatype"`
	Collection  flexibleText `json:"collection"`
	Date        string       `json:"date"`
}

// flexibleText decodes fields that Internet Archive may return as a string,
// an array of strings, or null.
type flexibleText []string

func (f *flexibleText) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = nil
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexibleText{strings.TrimSpace(s)}
		return nil
	}
	var items []any
	if err := json.Unmarshal(data, &items); err != nil {
		return err
	}
	out := make([]string, 0, len(items))
	for _, item := range items {
		if s, ok := item.(string); ok {
			if t := strings.TrimSpace(s); t != "" {
				out = append(out, t)
			}
		}
	}
	*f = out
	return nil
}

var (
	htmlTagPattern    = regexp.MustCompile(`(?s)<[^>]*>`)
	htmlBreakPattern  = regexp.MustCompile(`(?i)<(br|/p|/div|/li)[^>]*>`)
	whitespacePattern = regexp.MustCompile(`\s+`)
)

func lucenePhrase(value string) string {
	cleaned := strings.ReplaceAll(strings.TrimSpace(value), `"`, " ")
	cleaned = strings.Join(strings.Fields(cleaned), " ")
	return `"` + cleaned + `"`
}

func plainText(raw string) string {
	raw = htmlBreakPattern.ReplaceAllString(raw, " ")
	raw = htmlTagPattern.ReplaceAllString(raw, " ")
	raw = html.UnescapeString(raw)
	return strings.TrimSpace(whitespacePattern.ReplaceAllString(raw, " "))
}

func (p *Provider) Search(ctx context.Context, cc official.CallContext, kind string, q official.Query) (any, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		title = strings.TrimSpace(q.Query)
	}
	if title == "" {
		return nil, errors.New("书名为空，无法搜索")
	}
	query := "title:(" + lucenePhrase(title) + ")"
	if author := strings.TrimSpace(q.Author); author != "" {
		query += " AND creator:(" + lucenePhrase(author) + ")"
	}
	query += " AND mediatype:(texts OR audio)"

	params := url.Values{}
	params.Set("q", query)
	for _, field := range []string{
		"identifier", "title", "creator", "description", "subject",
		"language", "mediatype", "collection", "date",
	} {
		params.Add("fl[]", field)
	}
	params.Set("rows", "10")
	params.Set("page", "1")
	params.Set("output", "json")
	params.Add("sort[]", "downloads desc")

	var resp searchResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.baseURL + "/advancedsearch.php?" + params.Encode(),
		UserAgent: official.UserAgent(cc.Version, "InternetArchive", cc.ContactEmail),
	}, &resp)
	if err != nil {
		if status, ok := official.StatusCode(err); ok {
			switch status {
			case 400:
				return nil, errors.New("Internet Archive 搜索请求无效")
			case 429, 503:
				return nil, errors.New("Internet Archive 请求过于频繁或暂时不可用，请稍后重试")
			default:
				return nil, errors.New("Internet Archive 返回状态码 " + strconv.Itoa(status))
			}
		}
		return nil, errors.New("Internet Archive 搜索失败：" + official.NetworkFailureMessage(ctx, err))
	}

	out := make([]official.BookCandidate, 0, len(resp.Response.Docs))
	for _, item := range resp.Response.Docs {
		if len(out) >= 10 {
			break
		}
		identifier := strings.TrimSpace(item.Identifier)
		bookTitle := ""
		if len(item.Title) > 0 {
			bookTitle = strings.TrimSpace(item.Title[0])
		}
		if identifier == "" || bookTitle == "" {
			continue
		}
		descriptions := make([]string, 0, len(item.Description))
		for _, d := range item.Description {
			if text := plainText(d); text != "" {
				descriptions = append(descriptions, text)
			}
		}
		out = append(out, official.BookCandidate{
			Title:       bookTitle,
			Author:      strings.Join(cleanStrings(item.Creator), "、"),
			Description: strings.Join(descriptions, " "),
			CoverURL:    p.baseURL + "/services/img/" + url.PathEscape(identifier),
			SourceURL:   p.baseURL + "/details/" + url.PathEscape(identifier),
			Tags:        official.NormalizeList(item.Subject...),
		})
	}
	return out, nil
}

func cleanStrings(values []string) []string {
	out := make([]string, 0, len(values))
	for _, value := range values {
		if s := strings.TrimSpace(value); s != "" {
			out = append(out, s)
		}
	}
	return out
}
