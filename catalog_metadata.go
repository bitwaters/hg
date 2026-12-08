package main

import (
	"context"
	"encoding/json"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http"
	"sync"
	"time"
)

type publicMetadataEntry struct {
	Drama drama
	Until time.Time
}

var publicMetadata = struct {
	sync.Mutex
	items map[string]publicMetadataEntry
}{items: map[string]publicMetadataEntry{}}
var metadataSlots = make(chan struct{}, 2)

func seriesMetadata(s *model.Series) drama {
	kind := "unsupported"
	switch s.ContentType {
	case model.ContentUnknown, model.ContentShortSeries, model.ContentShortPlay, model.ContentMotionComic, model.ContentUnrealShortPlay:
		kind = dramaType(s.ContentType)
	}
	return drama{ID: s.ID, ContentType: kind, Tags: seriesTags(s), SeasonIndex: s.SeasonIndex, AlbumID: s.RelatedAlbumID}
}
func rememberMetadata(d drama) {
	publicMetadata.Lock()
	defer publicMetadata.Unlock()
	if len(publicMetadata.items) >= 1000 {
		var oldest string
		var until time.Time
		for id, e := range publicMetadata.items {
			if oldest == "" || e.Until.Before(until) {
				oldest = id
				until = e.Until
			}
		}
		delete(publicMetadata.items, oldest)
	}
	until := time.Now().Add(6 * time.Hour)
	if d.ContentType == "unknown" || d.ContentType == "" {
		until = time.Now().Add(5 * time.Minute)
	}
	publicMetadata.items[d.ID] = publicMetadataEntry{Drama: drama{ID: d.ID, ContentType: d.ContentType, Tags: d.Tags, SeasonIndex: d.SeasonIndex, AlbumID: d.AlbumID}, Until: until}
}
func cachedMetadata(ids []string) ([]drama, []drama) {
	publicMetadata.Lock()
	defer publicMetadata.Unlock()
	ready, missing := []drama{}, []drama{}
	for _, id := range ids {
		if e, ok := publicMetadata.items[id]; ok && time.Now().Before(e.Until) {
			ready = append(ready, e.Drama)
		} else {
			missing = append(missing, drama{ID: id})
		}
	}
	return ready, missing
}
func (a *adapter) serveCatalogMetadata(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeJSON(w, 405, map[string]string{"error": "只支持 POST"})
		return
	}
	var in struct {
		IDs []string `json:"ids"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&in) != nil || len(in.IDs) < 1 || len(in.IDs) > 24 {
		writeJSON(w, 400, map[string]string{"error": "分类批次无效"})
		return
	}
	ids := []string{}
	seen := map[string]bool{}
	for _, id := range in.IDs {
		if !numericID.MatchString(id) {
			writeJSON(w, 400, map[string]string{"error": "剧集ID无效"})
			return
		}
		if !seen[id] {
			ids = append(ids, id)
			seen[id] = true
		}
	}
	ready, missing := cachedMetadata(ids)
	if len(missing) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		select {
		case metadataSlots <- struct{}{}:
			defer func() { <-metadataSlots }()
		case <-ctx.Done():
			apiError(w, ctx.Err())
			return
		}
		// Another batch may have filled the public-only metadata while this waited.
		ready, missing = cachedMetadata(ids)
		if len(missing) > 0 {
			c, release, err := a.acquireGuest(ctx)
			defer release()
			if err != nil {
				apiError(w, err)
				return
			}
			requested := []string{}
			for _, d := range missing {
				requested = append(requested, d.ID)
			}
			details, err := c.GetSeriesBatch(ctx, requested)
			if err != nil {
				apiError(w, err)
				return
			}
			for _, d := range details {
				if d.Series == nil || !seen[d.Series.ID] {
					continue
				}
				rememberMetadata(seriesMetadata(d.Series))
				if len(d.Episodes) > 0 {
					if info, e := toDetail(d); e == nil {
						a.cacheCatalog("series:"+d.Series.ID, info)
					}
				}
			}
			ready, _ = cachedMetadata(ids)

		}
	}
	writeJSON(w, 200, map[string]any{"items": ready})
}
