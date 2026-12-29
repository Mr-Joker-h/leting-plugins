package wikidata

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"

	official "github.com/Mr-Joker-h/leting-plugins/internal/officialplugin"
)

const (
	defaultWikidataBase = "https://www.wikidata.org"
	defaultLang         = "zh"
)

// Options configures the provider. The base URLs default to the official
// Wikidata/Wikimedia hosts and are only overridden in tests.
type Options struct {
	WikidataBase  string
	WikipediaBase string
}

// Provider implements the Wikidata person metadata source.
type Provider struct {
	wikidataBase  string
	wikipediaBase string
}

// New builds a provider.
func New(opts Options) *Provider {
	base := strings.TrimRight(strings.TrimSpace(opts.WikidataBase), "/")
	if base == "" {
		base = defaultWikidataBase
	}
	return &Provider{
		wikidataBase:  base,
		wikipediaBase: strings.TrimRight(strings.TrimSpace(opts.WikipediaBase), "/"),
	}
}

func (p *Provider) ID() string      { return "wikidata" }
func (p *Provider) Label() string   { return "Wikidata" }
func (p *Provider) Kinds() []string { return []string{"author", "narrator"} }

var languages = []string{"zh", "zh-cn", "en"}

type searchResponse struct {
	Search []searchItem `json:"search"`
}

type searchItem struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type entitiesResponse struct {
	Entities map[string]entity `json:"entities"`
}

type entity struct {
	ID           string               `json:"id"`
	Labels       map[string]localized `json:"labels"`
	Descriptions map[string]localized `json:"descriptions"`
	Sitelinks    map[string]sitelink  `json:"sitelinks"`
	Claims       map[string][]claim   `json:"claims"`
}

type localized struct {
	Value string `json:"value"`
}

type sitelink struct {
	Site  string `json:"site"`
	Title string `json:"title"`
}

type claim struct {
	Mainsnak struct {
		Datavalue struct {
			Value struct {
				ID string `json:"id"`
			} `json:"value"`
		} `json:"datavalue"`
	} `json:"mainsnak"`
}

type summaryResponse struct {
	Extract     string `json:"extract"`
	Description string `json:"description"`
	Thumbnail   *struct {
		Source string `json:"source"`
	} `json:"thumbnail"`
	OriginalImage *struct {
		Source string `json:"source"`
	} `json:"originalimage"`
	ContentURLs struct {
		Desktop struct {
			Page string `json:"page"`
		} `json:"desktop"`
	} `json:"content_urls"`
}

func (p *Provider) userAgent(cc official.CallContext) string {
	return official.UserAgent(cc.Version, "Wikidata", cc.ContactEmail)
}

func (p *Provider) Search(ctx context.Context, cc official.CallContext, kind string, q official.Query) (any, error) {
	name := strings.TrimSpace(q.Name)
	if name == "" {
		name = strings.TrimSpace(q.Query)
	}
	if name == "" {
		return nil, errors.New("名称不能为空，无法搜索")
	}
	items, err := p.searchEntities(ctx, cc, name, defaultLang)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		items, err = p.searchEntities(ctx, cc, name, "en")
		if err != nil {
			return nil, err
		}
	}
	if len(items) == 0 {
		return []official.PersonCandidate{}, nil
	}
	ids := make([]string, 0, len(items))
	fallback := make(map[string]searchItem, len(items))
	for _, item := range items {
		id := strings.TrimSpace(item.ID)
		if id == "" || fallback[id].ID != "" {
			continue
		}
		fallback[id] = item
		ids = append(ids, id)
		if len(ids) >= 8 {
			break
		}
	}
	if len(ids) == 0 {
		return []official.PersonCandidate{}, nil
	}

	entities, eerr := p.fetchEntities(ctx, cc, ids)
	if eerr != nil {
		// Degrade gracefully to search results when the detail request fails.
		out := make([]official.PersonCandidate, 0, len(ids))
		for _, id := range ids {
			item := fallback[id]
			label := strings.TrimSpace(item.Label)
			if label == "" {
				label = id
			}
			out = append(out, official.PersonCandidate{
				Name:      label,
				Bio:       strings.TrimSpace(item.Description),
				SourceURL: "https://www.wikidata.org/wiki/" + url.PathEscape(id),
			})
		}
		return out, nil
	}

	type entry struct {
		id   string
		ent  entity
		item searchItem
		rank int
	}
	entries := make([]entry, 0, len(ids))
	for _, id := range ids {
		ent, ok := entities[id]
		if !ok || (ent.ID == "" && len(ent.Labels) == 0) {
			ent = entity{ID: id}
		}
		entries = append(entries, entry{id: id, ent: ent, item: fallback[id], rank: personRank(ent)})
	}
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].rank > entries[j].rank })

	out := make([]official.PersonCandidate, 0, len(entries))
	summaryBudget := 5
	for _, e := range entries {
		if len(out) >= 10 {
			break
		}
		label := localizedValue(e.ent.Labels, languages...)
		if label == "" {
			label = strings.TrimSpace(e.item.Label)
		}
		if label == "" {
			label = e.id
		}
		description := localizedValue(e.ent.Descriptions, languages...)
		if description == "" {
			description = strings.TrimSpace(e.item.Description)
		}
		candidate := official.PersonCandidate{
			Name:      label,
			Bio:       description,
			SourceURL: "https://www.wikidata.org/wiki/" + url.PathEscape(e.id),
		}
		if summaryBudget > 0 {
			if site, title, ok := preferredSitelink(e.ent.Sitelinks); ok {
				summaryBudget--
				if summary, serr := p.fetchSummary(ctx, cc, site, title); serr == nil && summary != nil {
					if extract := strings.TrimSpace(summary.Extract); extract != "" {
						candidate.Bio = extract
					}
					avatar := ""
					if summary.Thumbnail != nil {
						avatar = strings.TrimSpace(summary.Thumbnail.Source)
					}
					if avatar == "" && summary.OriginalImage != nil {
						avatar = strings.TrimSpace(summary.OriginalImage.Source)
					}
					candidate.AvatarURL = avatar
					if page := strings.TrimSpace(summary.ContentURLs.Desktop.Page); page != "" {
						candidate.SourceURL = page
					}
				}
			}
		}
		out = append(out, candidate)
	}
	return out, nil
}

func (p *Provider) searchEntities(ctx context.Context, cc official.CallContext, name, language string) ([]searchItem, error) {
	params := url.Values{}
	params.Set("action", "wbsearchentities")
	params.Set("format", "json")
	params.Set("search", name)
	params.Set("language", language)
	params.Set("uselang", language)
	params.Set("type", "item")
	params.Set("limit", "10")
	var resp searchResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.wikidataBase + "/w/api.php?" + params.Encode(),
		UserAgent: p.userAgent(cc),
	}, &resp)
	if err != nil {
		return nil, friendlyError(ctx, "Wikidata", err)
	}
	return resp.Search, nil
}

func (p *Provider) fetchEntities(ctx context.Context, cc official.CallContext, ids []string) (map[string]entity, error) {
	params := url.Values{}
	params.Set("action", "wbgetentities")
	params.Set("format", "json")
	params.Set("ids", strings.Join(ids, "|"))
	params.Set("props", "labels|descriptions|sitelinks|claims")
	params.Set("languages", "zh|zh-cn|en")
	params.Set("sitefilter", "zhwiki|enwiki")
	var resp entitiesResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       p.wikidataBase + "/w/api.php?" + params.Encode(),
		UserAgent: p.userAgent(cc),
	}, &resp)
	if err != nil {
		return nil, friendlyError(ctx, "Wikidata", err)
	}
	if resp.Entities == nil {
		return map[string]entity{}, nil
	}
	return resp.Entities, nil
}

func (p *Provider) fetchSummary(ctx context.Context, cc official.CallContext, site, title string) (*summaryResponse, error) {
	lang := "zh"
	if strings.HasPrefix(site, "en") {
		lang = "en"
	}
	base := p.wikipediaBase
	if base == "" {
		base = "https://" + lang + ".wikipedia.org"
	}
	page := url.PathEscape(strings.ReplaceAll(strings.TrimSpace(title), " ", "_"))
	var resp summaryResponse
	err := official.FetchJSON(ctx, cc.Client, official.Request{
		Method:    "GET",
		URL:       base + "/api/rest_v1/page/summary/" + page,
		UserAgent: p.userAgent(cc),
	}, &resp)
	if err != nil {
		return nil, err
	}
	return &resp, nil
}

func localizedValue(values map[string]localized, langs ...string) string {
	for _, lang := range langs {
		if v, ok := values[lang]; ok {
			if s := strings.TrimSpace(v.Value); s != "" {
				return s
			}
		}
	}
	return ""
}

func preferredSitelink(links map[string]sitelink) (site, title string, ok bool) {
	for _, candidate := range []string{"zhwiki", "enwiki"} {
		if link, exists := links[candidate]; exists {
			if t := strings.TrimSpace(link.Title); t != "" {
				return candidate, t, true
			}
		}
	}
	return "", "", false
}

// personRank prefers Wikidata entities that are instances of human (Q5).
func personRank(ent entity) int {
	for _, c := range ent.Claims["P31"] {
		id := strings.TrimSpace(c.Mainsnak.Datavalue.Value.ID)
		if id == "Q5" {
			return 1
		}
	}
	return 0
}

func friendlyError(ctx context.Context, service string, err error) error {
	if status, ok := official.StatusCode(err); ok {
		switch status {
		case 400:
			return errors.New(service + " 搜索请求无效")
		case 429, 503:
			return errors.New(service + " 请求过于频繁或暂时不可用，请稍后重试")
		default:
			return errors.New(service + " 返回状态码 " + strconv.Itoa(status))
		}
	}
	return fmt.Errorf("%s 搜索失败：%s", service, official.NetworkFailureMessage(ctx, err))
}
