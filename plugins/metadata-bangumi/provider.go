package bangumi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

const defaultBaseURL = "https://api.bgm.tv"

// Options configures the provider. BaseURL defaults to the official Bangumi
// API endpoint and is only overridden in tests.
type Options struct {
	BaseURL string
}

// Provider implements the Bangumi metadata source.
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

func (p *Provider) ID() string      { return "bangumi" }
func (p *Provider) Label() string   { return "Bangumi" }
func (p *Provider) Kinds() []string { return []string{"book", "novel"} }

type subject struct {
	ID       int64         `json:"id"`
	Type     int           `json:"type"`
	Name     string        `json:"name"`
	NameCN   string        `json:"name_cn"`
	Summary  string        `json:"summary"`
	Date     string        `json:"date"`
	Platform string        `json:"platform"`
	Images   images        `json:"images"`
	Infobox  []infoboxItem `json:"infobox"`
	Tags     []tag         `json:"tags"`
}

type images struct {
	Large  string `json:"large"`
	Common string `json:"common"`
	Medium string `json:"medium"`
	Small  string `json:"small"`
	Grid   string `json:"grid"`
}

type tag struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

type infoboxItem struct {
	Key   string          `json:"key"`
	Value json.RawMessage `json:"value"`
}

type searchRequest struct {
	Keyword string       `json:"keyword"`
	Sort    string       `json:"sort"`
	Filter  searchFilter `json:"filter"`
}

type searchFilter struct {
	Type []int `json:"type"`
}

type searchResponse struct {
	Data []subject `json:"data"`
	List []subject `json:"list"`
}

func (p *Provider) headers(cc official.CallContext) map[string]string {
	headers := map[string]string{
		"Accept":       "application/json",
		"Content-Type": "application/json",
	}
	if token := strings.TrimSpace(cc.Secret); token != "" {
		headers["Authorization"] = "Bearer " + token
	}
	return headers
}

func (p *Provider) userAgent(cc official.CallContext) string {
	return official.UserAgent(cc.Version, "Bangumi", cc.ContactEmail)
}

func (p *Provider) Search(ctx context.Context, cc official.CallContext, kind string, q official.Query) (any, error) {
	title := strings.TrimSpace(q.Title)
	if title == "" {
		title = strings.TrimSpace(q.Query)
	}
	if title == "" {
		return nil, errors.New("书名为空，无法搜索")
	}
	params := url.Values{}
	params.Set("limit", "10")
	params.Set("offset", "0")
	payload, err := json.Marshal(searchRequest{
		Keyword: title,
		Sort:    "match",
		Filter:  searchFilter{Type: []int{1}},
	})
	if err != nil {
		return nil, errors.New("构造请求失败")
	}
	var resp searchResponse
	err = official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "POST",
		URL:       p.baseURL + "/v0/search/subjects?" + params.Encode(),
		Body:      payload,
		Headers:   p.headers(cc),
		UserAgent: p.userAgent(cc),
	}, &resp)
	if err != nil {
		return nil, friendlyError(ctx, "Bangumi", err)
	}
	items := resp.Data
	if len(items) == 0 && len(resp.List) > 0 {
		items = resp.List
	}

	type builtCandidate struct {
		id        int64
		candidate official.BookCandidate
	}
	built := make([]builtCandidate, 0, len(items))
	seen := make(map[int64]bool, len(items))
	for _, item := range items {
		if len(built) >= 10 {
			break
		}
		if item.Type != 0 && item.Type != 1 {
			continue
		}
		if item.ID > 0 {
			if seen[item.ID] {
				continue
			}
			seen[item.ID] = true
		}
		c := subjectToCandidate(item)
		if strings.TrimSpace(c.Title) == "" {
			continue
		}
		built = append(built, builtCandidate{id: item.ID, candidate: c})
	}

	// Enrich at most four candidates sequentially from the official subject
	// detail endpoint when the search payload lacks useful fields.
	const enrichLimit = 4
	for i := 0; i < len(built) && i < enrichLimit; i++ {
		if built[i].id <= 0 {
			continue
		}
		c := built[i].candidate
		if c.Tags != "" && c.Author != "" && c.Description != "" && c.Genres != "" {
			continue
		}
		if detail, ok := p.fetchSubject(ctx, cc, built[i].id); ok {
			mergeCandidate(&built[i].candidate, subjectToCandidate(detail))
		}
	}

	out := make([]official.BookCandidate, 0, len(built))
	for _, item := range built {
		out = append(out, item.candidate)
	}
	return out, nil
}

func (p *Provider) fetchSubject(ctx context.Context, cc official.CallContext, id int64) (subject, bool) {
	var detail subject
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.baseURL + "/v0/subjects/" + strconv.FormatInt(id, 10),
		Headers:   p.headers(cc),
		UserAgent: p.userAgent(cc),
	}, &detail)
	if err != nil {
		return subject{}, false
	}
	return detail, true
}

func subjectToCandidate(s subject) official.BookCandidate {
	title := strings.TrimSpace(s.NameCN)
	if title == "" {
		title = strings.TrimSpace(s.Name)
	}
	author := strings.Join(infoboxTexts(s.Infobox, "作者", "原作", "著者", "著"), "、")
	genres := make([]string, 0, 4)
	if platform := strings.TrimSpace(s.Platform); platform != "" {
		genres = append(genres, platform)
	}
	genres = append(genres, infoboxTexts(s.Infobox, "类型", "流派", "类别", "体裁")...)
	styles := infoboxTexts(s.Infobox, "风格")
	source := ""
	if s.ID > 0 {
		source = fmt.Sprintf("https://bgm.tv/subject/%d", s.ID)
	}
	return official.BookCandidate{
		Title:       title,
		Author:      author,
		Description: strings.TrimSpace(s.Summary),
		CoverURL:    coverURL(s.Images),
		SourceURL:   source,
		Genres:      official.NormalizeList(genres...),
		Styles:      official.NormalizeList(styles...),
		Tags:        tagNames(s.Tags),
	}
}

func mergeCandidate(dst *official.BookCandidate, src official.BookCandidate) {
	if src.Title != "" {
		dst.Title = src.Title
	}
	if src.Author != "" {
		dst.Author = src.Author
	}
	if src.Description != "" {
		dst.Description = src.Description
	}
	if src.CoverURL != "" {
		dst.CoverURL = src.CoverURL
	}
	if src.SourceURL != "" {
		dst.SourceURL = src.SourceURL
	}
	if src.Genres != "" {
		dst.Genres = src.Genres
	}
	if src.Styles != "" {
		dst.Styles = src.Styles
	}
	if src.Tags != "" {
		dst.Tags = src.Tags
	}
}

func coverURL(imgs images) string {
	for _, raw := range []string{imgs.Large, imgs.Common, imgs.Medium, imgs.Small, imgs.Grid} {
		if candidate := official.NormalizeURL(raw); candidate != "" {
			return candidate
		}
	}
	return ""
}

func tagNames(tags []tag) string {
	if len(tags) == 0 {
		return ""
	}
	sorted := append([]tag(nil), tags...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Count > sorted[j].Count })
	names := make([]string, 0, len(sorted))
	for _, item := range sorted {
		if name := strings.TrimSpace(item.Name); name != "" {
			names = append(names, name)
		}
		if len(names) >= 20 {
			break
		}
	}
	return official.NormalizeList(names...)
}

func infoboxTexts(items []infoboxItem, keys ...string) []string {
	for _, key := range keys {
		out := make([]string, 0, 2)
		seen := make(map[string]bool)
		for _, item := range items {
			if strings.TrimSpace(item.Key) != key {
				continue
			}
			for _, value := range infoboxValueStrings(item.Value) {
				value = strings.TrimSpace(value)
				if value == "" {
					continue
				}
				dedupe := strings.ToLower(value)
				if seen[dedupe] {
					continue
				}
				seen[dedupe] = true
				out = append(out, value)
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	return nil
}

func infoboxValueStrings(raw json.RawMessage) []string {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return nil
	}
	return anyStrings(v)
}

func anyStrings(v any) []string {
	switch t := v.(type) {
	case string:
		if s := strings.TrimSpace(t); s != "" {
			return []string{s}
		}
	case json.Number:
		if s := strings.TrimSpace(t.String()); s != "" {
			return []string{s}
		}
	case []any:
		out := make([]string, 0, len(t))
		for _, item := range t {
			out = append(out, anyStrings(item)...)
		}
		return out
	case map[string]any:
		for _, key := range []string{"v", "value", "name", "text", "title"} {
			if item, ok := t[key]; ok {
				if values := anyStrings(item); len(values) > 0 {
					return values
				}
			}
		}
	}
	return nil
}

func friendlyError(ctx context.Context, service string, err error) error {
	if status, ok := official.StatusCode(err); ok {
		switch status {
		case 400:
			return errors.New(service + " 搜索请求无效")
		case 401, 403:
			return errors.New(service + " 访问令牌无效或权限不足，请检查插件设置中的 bangumiAccessToken")
		case 429:
			return errors.New(service + " 请求过于频繁，请稍后重试")
		default:
			return errors.New(service + " 返回状态码 " + strconv.Itoa(status))
		}
	}
	return errors.New(service + " 搜索失败：" + official.NetworkFailureMessage(ctx, err))
}
