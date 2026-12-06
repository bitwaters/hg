package main

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/beilunyang/openhongguo/sdk/model"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

type mediaIdentityKey struct{}
type mediaIdentity struct {
	Series  string
	Episode int
}
type packageRecord struct {
	Owner         string     `json:"owner"`
	Key           string     `json:"key"`
	Complete      bool       `json:"complete"`
	Used          time.Time  `json:"used"`
	Result        inspection `json:"result"`
	FirstMS       int64      `json:"firstMs"`
	CompleteMS    int64      `json:"completeMs"`
	Asset         string     `json:"asset,omitempty"`
	PrefixSeconds int        `json:"prefixSeconds,omitempty"`
	Demand        time.Time  `json:"demand,omitempty"`
	Hits          int        `json:"hits,omitempty"`
	RecentUntil   time.Time  `json:"recentUntil,omitempty"`
}

var segmentName = regexp.MustCompile(`^(index\.m3u8|init\.mp4|seg[0-9]{6}\.m4s)$`)

func packageSize(dir string) int64 {
	var total int64
	_ = filepath.WalkDir(dir, func(path string, d os.DirEntry, e error) error {
		if e == nil && !d.IsDir() {
			if s, e := d.Info(); e == nil {
				total += s.Size()
			}
		}
		return nil
	})
	return total
}
func writePackage(dir string, r packageRecord) error {
	b, e := json.Marshal(r)
	if e != nil {
		return e
	}
	return saveProfile(filepath.Join(dir, "record.json"), b)
}
func (a *adapter) prepareMedia(ctx context.Context, pb *model.Playback) (string, error) {
	if !mp4Delivery(ctx) && a.profileID != "" && os.Getenv("HONGGUO_STREAMING") != "0" {
		if url, e := a.prepareStream(ctx, pb); e == nil {
			return url, nil
		} else if expected, _ := ctx.Value(expectedAssetKey{}).(string); expected != "" {
			return "", e
		} else if prefixSeconds(ctx) > 0 {
			return "", e
		} else if ctx.Err() != nil {
			return "", ctx.Err()
		}
	}
	m := a.mediaCoordinator()
	m.Lock()
	room := m.cleanLocked(0)
	m.Unlock()
	if !room {
		return "", errors.New("媒体缓存空间不足")
	}
	return a.prepareMP4(ctx, pb)
}
func validFirstSegment(dir string) bool {
	b, e := os.ReadFile(filepath.Join(dir, "index.m3u8"))
	if e != nil || !strings.Contains(string(b), "#EXTINF:") {
		return false
	}
	for _, name := range []string{"init.mp4", "seg000000.m4s"} {
		if s, e := os.Stat(filepath.Join(dir, name)); e != nil || s.Size() == 0 {
			return false
		}
	}
	return true
}
func (a *adapter) serveSegment(w http.ResponseWriter, r *http.Request, token, name string) {
	if !segmentName.MatchString(name) {
		http.NotFound(w, r)
		return
	}
	m := a.mediaCoordinator()
	m.Lock()
	entry := m.files[token]
	if entry == nil || !entry.authorized(a) || entry.evicting || entry.record == nil {
		m.Unlock()
		http.NotFound(w, r)
		return
	}
	if entry.streamErr != nil {
		m.Unlock()
		http.Error(w, "视频分段生成失败，请重试", 502)
		return
	}
	complete := entry.record.Complete
	if !entry.active && !entry.record.Complete && !entry.promoting && !entry.background {
		m.Unlock()
		w.Header().Set("Retry-After", "2")
		http.Error(w, "视频生产已中断，需要重新准备", http.StatusServiceUnavailable)
		return
	}
	path := filepath.Join(entry.path, name)
	entry.readers++
	defer func() { m.Lock(); entry.readers--; m.Unlock() }()
	m.Unlock()
	file, e := os.Open(path)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	defer file.Close()
	stat, e := file.Stat()
	if e != nil {
		http.NotFound(w, r)
		return
	}
	if name == "index.m3u8" {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		if complete {
			b, err := os.ReadFile(path)
			if err != nil {
				http.Error(w, "媒体清单读取失败", 500)
				return
			}
			w.Write([]byte(strings.ReplaceAll(string(b), "#EXT-X-PLAYLIST-TYPE:EVENT", "#EXT-X-PLAYLIST-TYPE:VOD")))
			return
		}
	} else {
		w.Header().Set("Content-Type", "video/mp4")
	}
	http.ServeContent(w, r, name, stat.ModTime(), file)
}
