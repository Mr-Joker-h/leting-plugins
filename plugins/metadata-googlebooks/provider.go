package googlebooks

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

const defaultEndpoint = "https://www.googleapis.com/books/v1/volumes"

// Options configures the provider. Endpoint defaults to the official Google
// Books REST endpoint and is only overridden in tests.
type Options struct {
	Endpoint string
}

// Provider implements the Google Books metadata source.
type Provider struct {
	endpoint string
}

// New builds a provider.
func New(opts Options) *Provider {
	ep := strings.TrimSpace(opts.Endpoint)
	if ep == "" {
		ep = defaultEndpoint
	}
	return &Provider{endpoint: strings.TrimRight(ep, "/")}
}

func (p *Provider) ID() string      { return "googlebooks" }
func (p *Provider) Label() string   { return "Google Books" }
func (p *Provider) Kinds() []string { return []string{"book", "novel"} }

type volumesResponse struct {
	Items []volume `json:"items"`
}

type volume struct {
	ID         string     `json:"id"`
	VolumeInfo volumeInfo `json:"volumeInfo"`
}

type volumeInfo struct {
	Title               string   `json:"title"`
	Subtitle            string   `json:"subtitle"`
	Authors             []string `json:"authors"`
	Publisher           string   `json:"publisher"`
	PublishedDate       string   `json:"publishedDate"`
	Description         string   `json:"description"`
	Categories          []string `json:"categories"`
	Language            string   `json:"language"`
	InfoLink            string   `json:"infoLink"`
	CanonicalVolumeLink string   `json:"canonicalVolumeLink"`
	ImageLinks          struct {
		SmallThumbnail string `json:"smallThumbnail"`
		Thumbnail      string `json:"thumbnail"`
		Small          string `json:"small"`
		Medium         string `json:"medium"`
		Large          string `json:"large"`
		ExtraLarge     string `json:"extraLarge"`
	} `json:"imageLinks"`
}

func searchPhrase(value string) string {
	return `"` + strings.ReplaceAll(strings.TrimSpace(value), `"`, " ") + `"`
}

func (p *Provider) Search(ctx context.Context, cc official.CallContext, kind string, q official.Query) (any, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		title = strings.TrimSpace(q.Query)
	}
	if title == "" {
		return nil, errors.New("书名为空，无法搜索")
	}
	author := strings.TrimSpace(q.Author)

	clauses := []string{"intitle:" + searchPhrase(title)}
	if author != "" {
		clauses = append(clauses, "inauthor:"+searchPhrase(author))
	}
	params := url.Values{}
	params.Set("q", strings.Join(clauses, " "))
	params.Set("maxResults", strconv.Itoa(10))
	params.Set("printType", "books")
	params.Set("orderBy", "relevance")
	if key := strings.TrimSpace(cc.Secret); key != "" {
		params.Set("key", key)
	}
	rawURL := p.endpoint + "?" + params.Encode()

	var resp volumesResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       rawURL,
		UserAgent: official.UserAgent(cc.Version, "GoogleBooks", cc.ContactEmail),
		Headers:   map[string]string{"Accept": "application/json"},
	}, &resp)
	if err != nil {
		if status, ok := official.StatusCode(err); ok {
			switch status {
			case 400:
				return nil, errors.New("Google Books 搜索请求无效")
			case 403, 429:
				return nil, errors.New("Google Books 请求过于频繁或超出配额，请稍后重试（可在插件设置中配置 Google Books API Key）")
			default:
				return nil, errors.New("Google Books 返回状态码 " + strconv.Itoa(status))
			}
		}
		return nil, errors.New("Google Books 搜索失败：" + official.NetworkFailureMessage(ctx, err))
	}

	out := make([]official.BookCandidate, 0, len(resp.Items))
	for _, item := range resp.Items {
		if len(out) >= 10 {
			break
		}
		info := item.VolumeInfo
		bookTitle := strings.TrimSpace(info.Title)
		if bookTitle == "" {
			continue
		}
		source := strings.TrimSpace(info.CanonicalVolumeLink)
		if source == "" {
			source = strings.TrimSpace(info.InfoLink)
		}
		if source == "" && strings.TrimSpace(item.ID) != "" {
			source = "https://books.google.com/books?id=" + url.QueryEscape(strings.TrimSpace(item.ID))
		}
		out = append(out, official.BookCandidate{
			Title:       bookTitle,
			Author:      strings.Join(cleanStrings(info.Authors), "、"),
			Description: strings.TrimSpace(info.Description),
			CoverURL:    coverURL(info),
			SourceURL:   source,
			Genres:      categories(info.Categories),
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

func coverURL(info volumeInfo) string {
	for _, raw := range []string{
		info.ImageLinks.ExtraLarge,
		info.ImageLinks.Large,
		info.ImageLinks.Medium,
		info.ImageLinks.Small,
		info.ImageLinks.Thumbnail,
		info.ImageLinks.SmallThumbnail,
	} {
		cover := strings.TrimSpace(raw)
		if cover == "" {
			continue
		}
		if strings.HasPrefix(cover, "http://") {
			cover = "https://" + strings.TrimPrefix(cover, "http://")
		}
		if normalized := official.NormalizeURL(cover); normalized != "" {
			return normalized
		}
	}
	return ""
}

func categories(values []string) string {
	parts := make([]string, 0, len(values))
	for _, category := range values {
		parts = append(parts, strings.Split(category, "/")...)
	}
	return official.NormalizeList(parts...)
}
