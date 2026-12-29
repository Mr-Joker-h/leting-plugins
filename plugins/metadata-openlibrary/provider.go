package openlibrary

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strconv"
	"strings"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

const (
	defaultBaseURL    = "https://openlibrary.org"
	defaultCoversBase = "https://covers.openlibrary.org"
)

// Options configures the provider. BaseURL and CoversBase default to the
// official Open Library endpoints and are only overridden in tests.
type Options struct {
	BaseURL    string
	CoversBase string
}

// Provider implements the Open Library metadata source.
type Provider struct {
	baseURL    string
	coversBase string
}

// New builds a provider.
func New(opts Options) *Provider {
	base := strings.TrimRight(strings.TrimSpace(opts.BaseURL), "/")
	if base == "" {
		base = defaultBaseURL
	}
	covers := strings.TrimRight(strings.TrimSpace(opts.CoversBase), "/")
	if covers == "" {
		covers = defaultCoversBase
	}
	return &Provider{baseURL: base, coversBase: covers}
}

func (p *Provider) ID() string      { return "openlibrary" }
func (p *Provider) Label() string   { return "Open Library" }
func (p *Provider) Kinds() []string { return []string{"book", "novel", "author"} }

// flexText handles Open Library fields that may be a plain string or
// {type, value} objects (description, bio).
type flexText string

func (f *flexText) UnmarshalJSON(data []byte) error {
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" || trimmed == "null" {
		*f = ""
		return nil
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(data, &s); err != nil {
			return err
		}
		*f = flexText(s)
		return nil
	}
	var obj struct {
		Value string `json:"value"`
	}
	if err := json.Unmarshal(data, &obj); err != nil {
		return err
	}
	*f = flexText(obj.Value)
	return nil
}

type searchResponse struct {
	Docs []bookDoc `json:"docs"`
}

type bookDoc struct {
	Key             string   `json:"key"`
	Title           string   `json:"title"`
	AuthorName      []string `json:"author_name"`
	FirstPublish    int      `json:"first_publish_year"`
	Subjects        []string `json:"subject"`
	CoverID         int64    `json:"cover_i"`
	Languages       []string `json:"language"`
	EditionKey      []string `json:"edition_key"`
	InternetArchive []string `json:"ia"`
}

type workDetail struct {
	Description flexText `json:"description"`
	Subjects    []string `json:"subjects"`
}

type authorSearchResponse struct {
	Docs []authorDoc `json:"docs"`
}

type authorDoc struct {
	Key        string   `json:"key"`
	Name       string   `json:"name"`
	BirthDate  string   `json:"birth_date"`
	DeathDate  string   `json:"death_date"`
	TopWork    string   `json:"top_work"`
	WorkCount  int      `json:"work_count"`
	Alternates []string `json:"alternate_names"`
}

type authorDetail struct {
	Key       string   `json:"key"`
	Name      string   `json:"name"`
	Bio       flexText `json:"bio"`
	Photos    []int64  `json:"photos"`
	BirthDate string   `json:"birth_date"`
	DeathDate string   `json:"death_date"`
}

func (p *Provider) userAgent(cc official.CallContext) string {
	return official.UserAgent(cc.Version, "OpenLibrary", cc.ContactEmail)
}

func (p *Provider) Search(ctx context.Context, cc official.CallContext, kind string, q official.Query) (any, error) {
	if kind == "author" {
		return p.searchAuthor(ctx, cc, q)
	}
	return p.searchBook(ctx, cc, q)
}

func (p *Provider) searchBook(ctx context.Context, cc official.CallContext, q official.Query) (any, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		title = strings.TrimSpace(q.Query)
	}
	if title == "" {
		return nil, errors.New("书名为空，无法搜索")
	}
	author := strings.TrimSpace(q.Author)
	ua := p.userAgent(cc)

	params := url.Values{}
	params.Set("title", title)
	if author != "" {
		params.Set("author", author)
	}
	params.Set("limit", "10")
	params.Set("fields", "key,title,author_name,first_publish_year,subject,cover_i,language,edition_key,ia")
	var resp searchResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.baseURL + "/search.json?" + params.Encode(),
		UserAgent: ua,
	}, &resp)
	if err != nil {
		return nil, friendlyBookError(ctx, err)
	}

	out := make([]official.BookCandidate, 0, len(resp.Docs))
	detailBudget := 3
	for _, doc := range resp.Docs {
		if len(out) >= 10 {
			break
		}
		bookTitle := strings.TrimSpace(doc.Title)
		if bookTitle == "" {
			continue
		}
		description := ""
		subjects := doc.Subjects
		if detailBudget > 0 && strings.HasPrefix(doc.Key, "/works/") {
			detailBudget--
			if detail := p.fetchWork(ctx, cc, doc.Key); detail != nil {
				description = strings.TrimSpace(string(detail.Description))
				if len(detail.Subjects) > 0 {
					subjects = detail.Subjects
				}
			}
		}
		cover := ""
		if doc.CoverID > 0 {
			cover = p.coversBase + "/b/id/" + strconv.FormatInt(doc.CoverID, 10) + "-L.jpg"
		}
		source := ""
		if strings.HasPrefix(doc.Key, "/") {
			source = p.baseURL + doc.Key
		}
		out = append(out, official.BookCandidate{
			Title:       bookTitle,
			Author:      strings.Join(cleanStrings(doc.AuthorName), "、"),
			Description: description,
			CoverURL:    cover,
			SourceURL:   source,
			Tags:        official.NormalizeList(subjects...),
		})
	}
	return out, nil
}

func (p *Provider) fetchWork(ctx context.Context, cc official.CallContext, key string) *workDetail {
	var detail workDetail
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.baseURL + strings.TrimRight(key, "/") + ".json",
		UserAgent: p.userAgent(cc),
	}, &detail)
	if err != nil {
		return nil
	}
	return &detail
}

func (p *Provider) searchAuthor(ctx context.Context, cc official.CallContext, q official.Query) (any, error) {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		name = strings.TrimSpace(q.Query)
	}
	if name == "" {
		return nil, errors.New("名称不能为空，无法搜索")
	}
	ua := p.userAgent(cc)
	params := url.Values{}
	params.Set("q", name)
	params.Set("limit", "10")
	var resp authorSearchResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.baseURL + "/search/authors.json?" + params.Encode(),
		UserAgent: ua,
	}, &resp)
	if err != nil {
		return nil, friendlyBookError(ctx, err)
	}
	out := make([]official.PersonCandidate, 0, len(resp.Docs))
	detailBudget := 4
	for _, doc := range resp.Docs {
		if len(out) >= 10 {
			break
		}
		authorName := strings.TrimSpace(doc.Name)
		key := strings.TrimSpace(doc.Key)
		if authorName == "" || key == "" {
			continue
		}
		candidate := official.PersonCandidate{
			Name:      authorName,
			SourceURL: p.baseURL + "/authors/" + url.PathEscape(key),
		}
		if detailBudget > 0 {
			detailBudget--
			if detail := p.fetchAuthor(ctx, cc, key); detail != nil {
				if localName := strings.TrimSpace(detail.Name); localName != "" {
					candidate.Name = localName
				}
				candidate.Bio = strings.TrimSpace(string(detail.Bio))
				if len(detail.Photos) > 0 && detail.Photos[0] > 0 {
					candidate.AvatarURL = p.coversBase + "/a/id/" + strconv.FormatInt(detail.Photos[0], 10) + "-L.jpg"
				}
			}
		}
		out = append(out, candidate)
	}
	return out, nil
}

func (p *Provider) fetchAuthor(ctx context.Context, cc official.CallContext, key string) *authorDetail {
	var detail authorDetail
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.baseURL + "/authors/" + url.PathEscape(strings.TrimSpace(key)) + ".json",
		UserAgent: p.userAgent(cc),
	}, &detail)
	if err != nil {
		return nil
	}
	return &detail
}

func friendlyBookError(ctx context.Context, err error) error {
	if status, ok := official.StatusCode(err); ok {
		switch status {
		case 429, 503:
			return errors.New("Open Library 请求过于频繁或暂时不可用，请稍后重试")
		case 404:
			return errors.New("Open Library 未找到对应资源")
		default:
			return errors.New("Open Library 返回状态码 " + strconv.Itoa(status))
		}
	}
	return errors.New("Open Library 搜索失败：" + official.NetworkFailureMessage(ctx, err))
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
