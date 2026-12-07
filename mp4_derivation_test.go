package main

import (
	"context"
	"github.com/beilunyang/openhongguo/sdk/model"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMP4DerivesCompleteHLSWithoutContactingSourceAndRestores(t *testing.T) {
	bin := ffmpegPath()
	if bin == "" {
		t.Skip("FFmpeg not installed")
	}
	a, m := testCache(t)
	a.profileID = strings.Repeat("a", 40)
	token := strings.Repeat("b", 40)
	dir := filepath.Join(m.dir, token)
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	args := []string{"-hide_banner", "-loglevel", "error", "-f", "lavfi", "-i", "color=c=black:s=160x240:r=10", "-t", "2", "-c:v", "libx264", "-threads", "1", "-pix_fmt", "yuv420p", "-f", "hls", "-hls_time", "1", "-hls_playlist_type", "vod", "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4", "-hls_segment_filename", filepath.Join(dir, "seg%06d.m4s"), filepath.Join(dir, "index.m3u8")}
	if err := exec.CommandContext(ctx, bin, args...).Run(); err != nil {
		t.Fatal(err)
	}
	pb := &model.Playback{VideoID: "verified-video", DurationSeconds: 2, Streams: []model.Stream{{Definition: "1080p", Codec: "h264", URL: "https://unreachable-test.qznovelvod.com/source.mp4"}}}
	e := &cachedMedia{owner: a, token: token, path: dir, used: time.Now(), record: &packageRecord{Asset: canonicalMediaKey(pb.VideoID, "", "1080p", "h264"), Complete: true}}
	m.files[token] = e
	ctx = context.WithValue(ctx, mediaIdentityKey{}, mediaIdentity{Series: "7710503618658454553", Episode: 1})
	url, err := a.prepareMP4(ctx, pb)
	if err != nil {
		t.Fatal("HLS derivation unnecessarily contacted source or failed", err)
	}
	out := m.files[mediaToken(url)]
	if out == nil || !out.record.Complete || out.record.Result.MediaType != "mp4" {
		t.Fatal("derived output not catalogued")
	}
	info, _ := exec.CommandContext(ctx, bin, "-hide_banner", "-i", filepath.Join(out.path, "output.mp4")).CombinedOutput()
	if !completeMP4Duration(string(info), 2) {
		t.Fatal("derived MP4 is incomplete")
	}
	m.Lock()
	m.flushDirtyLocked()
	m.Unlock()
	root := newAdapter()
	root.mediaCoordinator().dir = m.dir
	root.restorePackages()
	restored := root.mediaCoordinator().files[out.token]
	if restored == nil || !restored.record.Complete {
		t.Fatal("MP4 cache not recovered after restart")
	}
	b := newAdapter()
	b.profileID = a.profileID
	b.coordinator = root.mediaCoordinator()
	b.bindPackages()
	if b.mediaFiles[out.token] != filepath.Join(out.path, "output.mp4") {
		t.Fatal("restored media route points at directory")
	}
}
