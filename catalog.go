package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/beilunyang/openhongguo/sdk"
	"github.com/beilunyang/openhongguo/sdk/model"
)

type drama struct {
	ContentType  string   `json:"contentType,omitempty"`
	ID           string   `json:"id"`
	Title        string   `json:"title"`
	Description  string   `json:"description"`
	Cover        string   `json:"cover"`
	EpisodeCount int      `json:"episodeCount"`
	Tags         []string `json:"tags,omitempty"`
	SeasonIndex  int      `json:"seasonIndex,omitempty"`
	AlbumID      string   `json:"albumId,omitempty"`
	Match        string   `json:"match,omitempty"`
}
type dramaDetail struct {
	drama
	Episodes []episode `json:"episodes"`
	Status   string    `json:"status"`
}
type catalogPage struct {
	Items   []drama `json:"items"`
	Cursor  string  `json:"cursor,omitempty"`
	HasMore bool    `json:"hasMore"`
	Source  string  `json:"source"`
	Session string  `json:"session,omitempty"`
	Notice  string  `json:"notice,omitempty"`
}
type catalogCacheEntry struct {
	Data  []byte
	Until time.Time
}

func (a *adapter) cachedCatalog(key string) ([]byte, bool) {
	a.catalogMu.Lock()
	defer a.catalogMu.Unlock()
	e, ok := a.catalogCache[key]
	if !ok || time.Now().After(e.Until) {
		return nil, false
	}
	return e.Data, true
}
func (a *adapter) cacheCatalog(key string, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		return
	}
	a.catalogMu.Lock()
	defer a.catalogMu.Unlock()
	if a.catalogCache == nil {
		a.catalogCache = map[string]catalogCacheEntry{}
	}
	if len(a.catalogCache) >= 40 {
		oldest := ""
		var when time.Time
		for k, e := range a.catalogCache {
			if oldest == "" || e.Until.Before(when) {
				oldest = k
				when = e.Until
			}
		}
		delete(a.catalogCache, oldest)
	}
	a.catalogCache[key] = catalogCacheEntry{Data: b, Until: time.Now().Add(5 * time.Minute)}
}

var officialPosterHash = regexp.MustCompile(`^/novel-pic/([a-f0-9]{32})~`)

func safeCover(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Host == "" {
		return ""
	}
	if u.Scheme == "http" {
		u.Scheme = "https"
	}
	if u.Scheme != "https" {
		return ""
	}
	// The App supplies HEIC covers. The official website's public JPEG rendition
	// preserves the same content hash and works in browsers without HEIC support.
	if strings.HasSuffix(u.Hostname(), ".fqnovelpic.com") && strings.HasSuffix(u.Path, ".heic") {
		if match := officialPosterHash.FindStringSubmatch(u.Path); len(match) > 1 {
			return "https://p3-novel.byteimg.com/novel-pic/" + match[1] + "~tplv-shrink:640:0.image"
		}
	}
	return u.String()
}
func summaryDrama(s model.SeriesSummary) drama {
	return drama{ID: s.ID, Title: s.Title, Description: s.Description, Cover: safeCover(s.CoverURL), EpisodeCount: s.EpisodeCount}
}
func toDetail(d model.SeriesDetail) (*dramaDetail, error) {
	if d.Series == nil || !numericID.MatchString(d.Series.ID) || len(d.Episodes) > 5000 {
		return nil, errors.New("官方未返回有效的剧集资料")
	}
	out := &dramaDetail{drama: summaryDrama(d.Series.SeriesSummary), Status: d.Series.Status.String(), Episodes: []episode{}}
	out.ContentType = dramaType(d.Series.ContentType)
	out.Tags = seriesTags(d.Series)
	out.SeasonIndex = d.Series.SeasonIndex
	out.AlbumID = d.Series.RelatedAlbumID
	for _, e := range d.Episodes {
		if !numericID.MatchString(e.ID) || e.Number < 1 || e.Number > 5000 {
			continue
		}
		state := "unavailable"
		if e.Playable {
			state = "listed"
		}
		out.Episodes = append(out.Episodes, episode{Number: e.Number, ID: e.ID, State: state})
	}
	return out, nil
}
func validCatalogQuery(q, cursor, category string) bool {
	return utf8.RuneCountInString(q) <= 80 && len(cursor) <= 4096 && (category == "" || category == "all" || category == "romance" || category == "costume" || category == "suspense" || category == "comeback" || category == "family" || category == "fantasy" || category == "urban")
}
func apiError(w http.ResponseWriter, err error) {
	code, msg := guestError(err)
	status := http.StatusBadGateway
	if capacityFailure(err) {
		status = http.StatusTooManyRequests
	}
	writeJSON(w, status, map[string]string{"code": code, "error": msg})
}
func (a *adapter) serveCatalog(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "只支持 GET"})
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	category := r.URL.Query().Get("category")
	kind := r.URL.Query().Get("type")
	if kind == "" {
		kind = "all"
	}
	if kind != "all" && kind != "live" && kind != "comic" {
		writeJSON(w, 400, map[string]string{"error": "内容类型无效"})
		return
	}
	cursor := r.URL.Query().Get("cursor")
	if !validCatalogQuery(q, cursor, category) {
		writeJSON(w, 400, map[string]string{"error": "搜索词过长、分页无效或分类不支持"})
		return
	}
	key := "catalog:" + kind + ":" + url.Values{"q": {q}, "category": {category}, "cursor": {cursor}, "session": {r.URL.Query().Get("session")}}.Encode()
	if b, ok := a.cachedCatalog(key); ok && r.URL.Query().Get("refresh") != "1" {
		writeRawJSON(w, b)
		return
	}
	session := r.URL.Query().Get("session")
	scope := kind + "/" + q + "/" + category
	upstream := ""
	if cursor != "" {
		var ok bool
		upstream, ok = a.readFeedCursor(cursor, session, scope)
		if !ok {
			writeJSON(w, 409, map[string]string{"error": "推荐会话已过期，请换一批或重新搜索。"})
			return
		}
	} else {
		session = randomToken()
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client, releaseGuest, err := a.acquireGuest(ctx)
	defer releaseGuest()
	if err != nil {
		apiError(w, err)
		return
	}
	var page *sdk.Page[model.SeriesSummary]
	if q != "" || kind != "all" || (category != "" && category != "all") {
		if q == "" {
			q = map[string]string{"romance": "甜宠", "costume": "古装", "suspense": "悬疑", "comeback": "逆袭", "family": "家庭", "fantasy": "玄幻", "urban": "都市"}[category]
		}
		if q == "" {
			q = "短剧"
			if kind == "comic" {
				q = "漫剧"
			}
		}
		opts := sdk.SearchOptions{Cursor: upstream, PageSize: 24, Tab: "剧集"}
		if kind != "all" {
			opts.Tab = "综合"
			if kind == "live" {
				opts.Filters = []string{sdk.SearchFilterShortPlay}
			} else {
				opts.Filters = []string{sdk.SearchFilterComic, sdk.SearchFilterAIComic}
			}
		}
		page, err = client.Search(ctx, q, opts)
	} else {
		page, err = client.Discover(ctx, sdk.DiscoverOptions{Cursor: upstream})
	}
	if err != nil {
		apiError(w, err)
		return
	}
	out := catalogPage{Items: []drama{}, HasMore: page.HasMore && page.Cursor != "" && page.Cursor != upstream, Session: session, Source: "官方客户端游客推荐（保留官方顺序）"}
	if out.HasMore {
		out.Cursor = a.makeFeedCursor(page.Cursor, session, scope)
	}
	if q != "" {
		out.Source = "官方剧集搜索"
	}
	seen := map[string]bool{}
	for _, s := range page.Items {
		if numericID.MatchString(s.ID) && s.Title != "" && !seen[s.ID] {
			out.Items = append(out.Items, summaryDrama(s))
			seen[s.ID] = true
		}
	}
	if q != "" || kind != "all" || category != "" && category != "all" {
		out.Items, err = a.hydrateDramas(ctx, client, out.Items)
		if err != nil {
			writeJSON(w, 502, map[string]string{"error": "剧集分类资料暂时无法读取，请重试。"})
			return
		}
		for i := range out.Items {
			out.Items[i].Match = titleMatch(out.Items[i].Title, q)
		}
	}
	if category != "" && category != "all" {
		filtered := []drama{}
		for _, d := range out.Items {
			if matchesCategory(d.Tags, category) {
				filtered = append(filtered, d)
			}
		}
		out.Items = filtered
		out.Notice = "按官方题材标签筛选；候选来自官方搜索"
	}
	if kind != "all" {
		filtered := []drama{}
		for _, d := range out.Items {
			if d.ContentType == kind {
				filtered = append(filtered, d)
			}
		}
		out.Items = filtered
	}
	a.cacheCatalog(key, out)
	writeJSON(w, 200, out)
}
func (a *adapter) serveSeries(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "只支持 GET"})
		return
	}
	id := r.URL.Query().Get("id")
	if !numericID.MatchString(id) {
		writeJSON(w, 400, map[string]string{"error": "剧集 ID 无效"})
		return
	}
	key := "series:" + id
	if b, ok := a.cachedCatalog(key); ok {
		if _, upcoming := a.cachedCatalog("upcoming:" + id); upcoming {
			var d dramaDetail
			if json.Unmarshal(b, &d) == nil {
				d.Status = "coming_soon"
				for i := range d.Episodes {
					d.Episodes[i].State = "unavailable"
				}
				writeJSON(w, 200, d)
				return
			}
		}
		writeRawJSON(w, b)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
	defer cancel()
	client, releaseGuest, err := a.acquireGuest(ctx)
	defer releaseGuest()
	if err != nil {
		apiError(w, err)
		return
	}
	items, err := client.GetSeriesBatch(ctx, []string{id})
	if err != nil {
		apiError(w, err)
		return
	}
	if len(items) == 0 {
		writeJSON(w, 404, map[string]string{"error": "当前无法找到这部短剧"})
		return
	}
	out, err := toDetail(items[0])
	if err != nil {
		writeJSON(w, 502, map[string]string{"error": err.Error()})
		return
	}
	if _, upcoming := a.cachedCatalog("upcoming:" + id); upcoming {
		out.Status = "coming_soon"
		for i := range out.Episodes {
			out.Episodes[i].State = "unavailable"
		}
	}
	a.cacheCatalog(key, out)
	writeJSON(w, 200, out)
}
func writeRawJSON(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(b)
}

func normalizedTitle(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || unicode.IsPunct(r) || unicode.IsSymbol(r) {
			return -1
		}
		return unicode.ToLower(r)
	}, s)
}
func titleMatch(title, q string) string {
	t, w := normalizedTitle(title), normalizedTitle(q)
	if w != "" && t == w {
		return "exact"
	}
	if w != "" && strings.Contains(t, w) {
		return "title"
	}
	return "related"
}
func seriesTags(s *model.Series) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, r := range s.Rows {
		if r.Kind != model.InfoCategory && r.Kind != model.InfoTags && r.Kind != model.InfoPlotTag {
			continue
		}
		for _, tag := range strings.FieldsFunc(r.Text, func(c rune) bool { return unicode.IsSpace(c) || strings.ContainsRune("、,，/·|", c) }) {
			if tag != "" && !seen[tag] {
				out = append(out, tag)
				seen[tag] = true
			}
		}
	}
	return out
}
func matchesCategory(tags []string, c string) bool {
	words := map[string][]string{"romance": {"甜宠", "爱情", "恋爱", "言情"}, "costume": {"古装", "古代", "宫廷", "仙侠"}, "comeback": {"逆袭", "重生", "战神"}, "suspense": {"悬疑", "推理", "探案"}, "family": {"家庭", "亲情", "萌宝"}, "fantasy": {"玄幻", "奇幻", "仙侠", "修仙"}, "urban": {"都市", "职场", "商战"}}
	for _, t := range tags {
		for _, w := range words[c] {
			if strings.Contains(t, w) {
				return true
			}
		}
	}
	return false
}

type seriesBatchReader interface {
	GetSeriesBatch(context.Context, []string) ([]model.SeriesDetail, error)
}

func (a *adapter) hydrateDramas(ctx context.Context, c seriesBatchReader, items []drama) ([]drama, error) {
	if len(items) == 0 {
		return items, nil
	}
	ids := make([]string, 0, len(items))
	for _, d := range items {
		ids = append(ids, d.ID)
	}
	ready, missing := cachedMetadata(ids)
	cachedByID := make(map[string]drama, len(ready))
	for _, d := range ready {
		cachedByID[d.ID] = d
	}
	byID := map[string]*model.Series{}
	if len(missing) > 0 {
		missingIDs := make([]string, 0, len(missing))
		for _, d := range missing {
			missingIDs = append(missingIDs, d.ID)
		}
		details, e := c.GetSeriesBatch(ctx, missingIDs)
		if e != nil {
			return nil, e
		}
		for _, d := range details {
			if d.Series != nil {
				if len(d.Episodes) > 0 {
					if detail, err := toDetail(d); err == nil {
						a.cacheCatalog("series:"+d.Series.ID, detail)
					}
				}
				byID[d.Series.ID] = d.Series
			}
		}
	}
	out := make([]drama, 0, len(items))
	for _, d := range items {
		if s := byID[d.ID]; s != nil {
			metadata := seriesMetadata(s)
			if metadata.ContentType == "unsupported" {
				rememberMetadata(metadata)
				continue
			}
			d = summaryDrama(s.SeriesSummary)
			d.ContentType = dramaType(s.ContentType)
			d.Tags = seriesTags(s)
			d.SeasonIndex = s.SeasonIndex
			d.AlbumID = s.RelatedAlbumID
			rememberMetadata(d)
		} else if m, ok := cachedByID[d.ID]; ok {
			if m.ContentType == "unsupported" {
				continue
			}
			d.ContentType = m.ContentType
			d.Tags = m.Tags
			d.SeasonIndex = m.SeasonIndex
			d.AlbumID = m.AlbumID
		} else {
			return nil, errors.New("剧集分类资料不完整")
		}
		out = append(out, d)
	}
	return out, nil
}

func dramaType(t model.ContentType) string {
	switch t {
	case model.ContentShortSeries, model.ContentShortPlay:
		return "live"
	case model.ContentMotionComic:
		return "comic"
	default:
		return "unknown"
	}
}
