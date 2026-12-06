package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"time"
)

type officialHomeSection struct {
	Title string  `json:"title"`
	Items []drama `json:"items"`
}

func parseOfficialHome(body []byte) ([]officialHomeSection, error) {
	m := routerAssignment.FindIndex(body)
	if m == nil {
		return nil, errors.New("官网首页结构发生变化")
	}
	var root struct {
		Loader map[string]json.RawMessage `json:"loaderData"`
	}
	if json.NewDecoder(bytes.NewReader(body[m[1]-1:])).Decode(&root) != nil {
		return nil, errors.New("官网首页数据无法解析")
	}
	var page struct {
		Success  bool `json:"homeSectionsSuccess"`
		Sections []struct {
			Title  string `json:"tab_name"`
			Videos []struct {
				ID         string `json:"series_id"`
				Title      string `json:"series_title"`
				Intro      string `json:"series_intro"`
				Cover      string `json:"series_cover"`
				Count      int    `json:"episode_cnt"`
				Categories []struct {
					Name string `json:"name"`
				} `json:"category_list"`
			} `json:"video_list"`
		} `json:"homeSections"`
	}
	if json.Unmarshal(root.Loader["page"], &page) != nil || !page.Success {
		return nil, errors.New("官网首页暂未返回热播列表")
	}
	out := []officialHomeSection{}
	for _, s := range page.Sections {
		section := officialHomeSection{Title: s.Title, Items: []drama{}}
		for _, v := range s.Videos {
			if numericID.MatchString(v.ID) && v.Title != "" {
				d := drama{ID: v.ID, Title: v.Title, Description: v.Intro, Cover: safeCover(v.Cover), EpisodeCount: v.Count}
				for _, tag := range v.Categories {
					d.Tags = append(d.Tags, tag.Name)
				}
				section.Items = append(section.Items, d)
			}
		}
		out = append(out, section)
	}
	return out, nil
}
func (a *adapter) serveOfficialHome(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeJSON(w, 405, map[string]string{"error": "只支持 GET"})
		return
	}
	if b, ok := a.cachedCatalog("official-home"); ok && r.URL.Query().Get("refresh") != "1" {
		writeRawJSON(w, b)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, officialOrigin+"/", nil)
	req.Header.Set("User-Agent", "Mozilla/5.0 HongguoPersonalPlayer/0.3")
	res, e := a.client.Do(req)
	if e != nil {
		writeJSON(w, 502, map[string]string{"error": "官网热播暂时无法读取"})
		return
	}
	defer res.Body.Close()
	b, e := io.ReadAll(io.LimitReader(res.Body, maxPageBytes+1))
	if e != nil || res.StatusCode != 200 || len(b) > maxPageBytes {
		writeJSON(w, 502, map[string]string{"error": "官网热播返回异常"})
		return
	}
	sections, e := parseOfficialHome(b)
	if e != nil {
		writeJSON(w, 502, map[string]string{"error": e.Error()})
		return
	}
	out := map[string]any{"sections": sections, "source": "官网公开热播（保留官网顺序）"}
	a.cacheCatalog("official-home", out)
	writeJSON(w, 200, out)
}
