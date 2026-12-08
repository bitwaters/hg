package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
)

func (a *adapter) restorePackages() {
	m := a.mediaCoordinator()
	_ = os.MkdirAll(m.dir, 0700)
	m.restoreInputs()
	files, _ := os.ReadDir(m.dir)
	for _, f := range files {
		path := filepath.Join(m.dir, f.Name())
		if !f.IsDir() {
			if strings.HasSuffix(f.Name(), ".mp4") || strings.HasSuffix(f.Name(), ".part") {
				_ = os.Remove(path)
			}
			continue
		}
		if !profilePattern.MatchString(f.Name()) {
			continue
		}
		data, e := os.ReadFile(filepath.Join(path, "record.json"))
		var record packageRecord
		if e != nil || len(data) > 1<<20 || json.Unmarshal(data, &record) != nil || !profilePattern.MatchString(record.Owner) || !numericID.MatchString(record.Result.SeriesID) || record.Result.CurrentEpisode < 1 {
			_ = os.RemoveAll(path)
			continue
		}
		expected := "/api/media/" + f.Name() + "/index.m3u8"
		mp4 := record.Result.MediaType == "mp4" && strings.HasSuffix(record.Asset, "/mp4")
		if mp4 {
			expected = "/api/media/" + f.Name()
		}
		if record.Result.MediaURL != expected {
			_ = os.RemoveAll(path)
			continue
		}
		if record.Complete && mp4 {
			if stat, err := os.Stat(filepath.Join(path, "output.mp4")); err != nil || stat.Size() == 0 {
				_ = os.RemoveAll(path)
				continue
			}
		}
		if record.Complete && !mp4 {
			b, _ := os.ReadFile(filepath.Join(path, "index.m3u8"))
			if !validFirstSegment(path) || !strings.Contains(string(b), "#EXT-X-ENDLIST") || !validPackageSegments(path, string(b)) {
				_ = os.RemoveAll(path)
				continue
			}
		}
		_ = os.RemoveAll(filepath.Join(path, "work"))
		if !record.Complete && record.PrefixSeconds > 0 && !validFirstSegment(path) {
			record.PrefixSeconds = 0
		}
		size := packageSize(path)
		if size > maxPackageBytes {
			_ = os.RemoveAll(path)
			continue
		}
		_, legacyErr := os.Stat(filepath.Join(path, "input"))
		m.files[f.Name()] = &cachedMedia{token: f.Name(), path: path, size: size, used: record.Used, record: &record, demand: record.Demand, hits: record.Hits, recentUntil: record.RecentUntil, hasLegacyInput: legacyErr == nil}
	}
	m.Lock()
	m.cleanLocked(0)
	m.Unlock()
}
func (a *adapter) bindPackages() {
	m := a.mediaCoordinator()
	m.Lock()
	defer m.Unlock()
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	if a.mediaFiles == nil {
		a.mediaFiles = map[string]string{}
	}
	if a.guestResults == nil {
		a.guestResults = map[string]*inspection{}
	}
	for token, e := range m.files {
		if e.owner == nil && e.record != nil && e.record.Owner == a.profileID {
			e.owner = a
			if e.record.Complete {
				r := e.record.Result
				a.mediaFiles[token] = e.path
				if e.record.Result.MediaType == "mp4" {
					a.mediaFiles[token] = filepath.Join(e.path, "output.mp4")
				}
				a.guestResults[e.record.Key] = &r
			}
		}
	}
}

func validPackageSegments(dir, playlist string) bool {
	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if !segmentName.MatchString(line) || !strings.HasSuffix(line, ".m4s") {
			return false
		}
		if stat, e := os.Stat(filepath.Join(dir, line)); e != nil || stat.Size() == 0 {
			return false
		}
	}
	return true
}
