package main

import (
	"encoding/json"
	"github.com/beilunyang/openhongguo/sdk/model"
	"strings"
)

type seasonEvidenceKey struct{}

// Keep only the explicit official series row; SDK title-search fallback is not proof of a season relationship.
func captureSeasonEvidence(body []byte, rows map[string]model.Season) {
	var env struct {
		Code  json.RawMessage `json:"code"`
		Cells []struct {
			Type int `json:"show_type"`
			Rows []struct {
				ID    json.RawMessage `json:"series_id"`
				Title string          `json:"title"`
				Cover string          `json:"cover"`
				Count int             `json:"episode_cnt"`
				Index int             `json:"season_index"`
			} `json:"video_data"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &env) != nil {
		return
	}
	code := strings.Trim(string(env.Code), "\"")
	if code != "" && code != "0" {
		return
	}
	for _, cell := range env.Cells {
		if cell.Type != 547 {
			continue
		}
		for _, r := range cell.Rows {
			id := strings.Trim(string(r.ID), "\"")
			if numericID.MatchString(id) {
				rows[id] = model.Season{SeriesID: id, Title: r.Title, CoverURL: r.Cover, EpisodeCount: r.Count, Index: r.Index}
			}
		}
	}
}
