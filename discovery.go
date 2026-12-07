package main

import (
	"context"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http"
	"sort"
	"time"
)

type feedCursor struct {
	Upstream, Session, Scope string
	Until                    time.Time
}

func (a *adapter) makeFeedCursor(up, session, scope string) string {
	a.cursorMu.Lock()
	defer a.cursorMu.Unlock()
	if a.feedCursors == nil {
		a.feedCursors = map[string]feedCursor{}
	}
	now := time.Now()
	for k, c := range a.feedCursors {
		if now.After(c.Until) {
			delete(a.feedCursors, k)
		}
	}
	if len(a.feedCursors) >= 256 {
		var oldest string
		var date time.Time
		for k, c := range a.feedCursors {
			if oldest == "" || c.Until.Before(date) {
				oldest = k
				date = c.Until
			}
		}
		delete(a.feedCursors, oldest)
	}
	token := randomToken()
	a.feedCursors[token] = feedCursor{up, session, scope, now.Add(30 * time.Minute)}
	return token
}
func (a *adapter) readFeedCursor(token, session, scope string) (string, bool) {
	a.cursorMu.Lock()
	defer a.cursorMu.Unlock()
	v, ok := a.feedCursors[token]
	return v.Upstream, ok && v.Session == session && v.Scope == scope && time.Now().Before(v.Until)
}

type seasonCard struct {
	drama
	Status    string `json:"status"`
	Confirmed bool   `json:"confirmed"`
}
type relatedResponse struct {
	SeasonsComplete bool         `json:"seasonsComplete"`
	Seasons         []seasonCard `json:"seasons"`
	Similar         []drama      `json:"similar"`
	Recommended     []drama      `json:"recommended"`
	Notice          string       `json:"notice"`
}

func (a *adapter) serveRelated(w http.ResponseWriter, r *http.Request) {
	id := r.URL.Query().Get("id")
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "只支持 GET"})
		return
	}
	if !numericID.MatchString(id) {
		writeJSON(w, 400, map[string]string{"error": "剧集ID无效"})
		return
	}
	key := "related:" + id
	if b, ok := a.cachedCatalog(key); ok {
		writeRawJSON(w, b)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	c, releaseGuest, e := a.acquireGuest(ctx)
	defer releaseGuest()
	if e != nil {
		apiError(w, e)
		return
	}
	base, e := c.GetSeries(ctx, id)
	if e != nil {
		apiError(w, e)
		return
	}
	out := relatedResponse{Seasons: []seasonCard{}, Similar: []drama{}, Recommended: []drama{}, Notice: "官方游客推荐可能为通用好剧；同题材按官方标签匹配"}
	evidence := map[string]model.Season{}
	seasonContext := context.WithValue(ctx, seasonEvidenceKey{}, evidence)
	album, seasonErr := c.Seasons(seasonContext, id)
	if seasonErr == nil {
		ids := []string{}
		for _, s := range album.Seasons {
			if numericID.MatchString(s.SeriesID) {
				ids = append(ids, s.SeriesID)
			}
		}
		if len(ids) > 30 {
			ids = ids[:30]
		}
		details, detailErr := c.GetSeriesBatch(ctx, ids)
		if detailErr != nil {
			out.Notice += "；部分季详情暂不可用，保留已取得的季目录"
		}
		out.Seasons = a.mergeSeasons(base, album.Seasons, evidence, details)
		out.SeasonsComplete = len(evidence) > 0 && len(out.Seasons) == len(evidence)

	} else {
		out.Notice += "；其他季资料暂时不可用"
	}
	rec, err := c.SeriesRecommend(ctx, id)
	if err == nil {
		for _, s := range rec.Items {
			if s.ID != id && numericID.MatchString(s.ID) {
				out.Recommended = append(out.Recommended, summaryDrama(s))
			}
		}
		if len(out.Recommended) > 12 {
			out.Recommended = out.Recommended[:12]
		}
		if hydrated, hydrateErr := a.hydrateDramas(ctx, c, out.Recommended); hydrateErr == nil {
			out.Recommended = hydrated
		} else {
			out.Notice += "；推荐标签暂不可用"
		}
		tags := seriesTags(base)
		for _, d := range out.Recommended {
			same := false
			for _, t := range tags {
				for _, dt := range d.Tags {
					if dt == t {
						same = true
					}
				}
			}
			if same {
				out.Similar = append(out.Similar, d)
			}
		}
	} else {
		out.Notice += "；官方推荐暂时不可用"
	}
	if len(out.Seasons) == 0 && len(out.Recommended) == 0 {
		writeJSON(w, 502, map[string]string{"error": "系列及推荐资料暂时不可用，请稍后重试"})
		return
	}
	a.cacheCatalog(key, out)
	writeJSON(w, 200, out)
}

func (a *adapter) mergeSeasons(base *model.Series, rows []model.Season, evidence map[string]model.Season, details []model.SeriesDetail) []seasonCard {
	byID := map[string]*model.Series{}
	for _, d := range details {
		if d.Series != nil {
			byID[d.Series.ID] = d.Series
		}
	}
	out := []seasonCard{}
	seen := map[string]bool{}
	for _, row := range rows {
		if !numericID.MatchString(row.SeriesID) || seen[row.SeriesID] {
			continue
		}
		seen[row.SeriesID] = true
		card := drama{ID: row.SeriesID, Title: row.Title, Cover: safeCover(row.CoverURL), EpisodeCount: row.EpisodeCount, SeasonIndex: row.Index}
		status := row.Status.String()
		confirmed := row.SeriesID == base.ID
		if d := byID[row.SeriesID]; d != nil {
			card = summaryDrama(d.SeriesSummary)
			card.SeasonIndex = row.Index
			card.AlbumID = d.RelatedAlbumID
			status = d.Status.String()
			confirmed = confirmed || (base.RelatedAlbumID != "" && base.RelatedAlbumID == d.RelatedAlbumID)
		}
		if official, ok := evidence[row.SeriesID]; ok {
			confirmed = true
			card.SeasonIndex = official.Index
			if official.EpisodeCount == 0 {
				card.EpisodeCount = 0
				status = "coming_soon"
				a.cacheCatalog("upcoming:"+row.SeriesID, true)
			}
		}
		out = append(out, seasonCard{card, status, confirmed})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].SeasonIndex < out[j].SeasonIndex })
	return out
}
