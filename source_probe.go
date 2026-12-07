package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Persist only bounded stream properties, never FFmpeg output, URLs or keys.
type sourceProbe struct {
	Video  string  `json:"video"`
	Audio  string  `json:"audio,omitempty"`
	Main8  bool    `json:"main8"`
	Width  int     `json:"width"`
	Height int     `json:"height"`
	FPS    float64 `json:"fps"`
}

var probeDimensions = regexp.MustCompile(`\b([0-9]{2,5})x([0-9]{2,5})\b`)
var probeFPS = regexp.MustCompile(`([0-9.]+) fps`)

func parseSourceProbe(metadata string) sourceProbe {
	var p sourceProbe
	for _, line := range strings.Split(metadata, "\n") {
		if strings.Contains(line, "Video:") {
			switch {
			case strings.Contains(line, "Video: h264"):
				p.Video = "h264"
			case strings.Contains(line, "Video: hevc"):
				p.Video = "hevc"
			}
			p.Main8 = strings.Contains(line, "yuv420p(") || strings.Contains(line, "yuv420p,") || strings.Contains(line, "yuv420p ")
			if p.Video == "hevc" {
				p.Main8 = p.Main8 && strings.Contains(line, "(Main)")
			}
			if d := probeDimensions.FindStringSubmatch(line); len(d) == 3 {
				p.Width, _ = strconv.Atoi(d[1])
				p.Height, _ = strconv.Atoi(d[2])
			}
			if f := probeFPS.FindStringSubmatch(line); len(f) == 2 {
				p.FPS, _ = strconv.ParseFloat(f[1], 64)
			}
		}
		if strings.Contains(line, "Audio:") {
			p.Audio = "other"
			if strings.Contains(line, "Audio: aac") {
				p.Audio = "aac"
			}
		}
	}
	return p
}
func probeSource(ctx context.Context, dir, source, key string) sourceProbe {
	path := filepath.Join(dir, "stream-probe-v1.json")
	var p sourceProbe
	if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &p) == nil && p.Video != "" {
		return p
	}
	args := []string{"-hide_banner", "-nostdin", "-protocol_whitelist", "file,http,tcp,crypto"}
	if key != "" {
		args = append(args, "-decryption_key", key)
	}
	args = append(args, "-i", source)
	info, _ := exec.CommandContext(ctx, ffmpegPath(), args...).CombinedOutput()
	p = parseSourceProbe(string(info))
	if ctx.Err() == nil && p.Video != "" {
		b, _ := json.Marshal(p)
		_ = os.WriteFile(path, b, 0600)
	}
	return p
}
func (p sourceProbe) copyAllowed(hevc bool) bool {
	if p.Audio != "" && p.Audio != "aac" {
		return false
	}
	if p.Video == "h264" {
		return p.Main8
	}
	return hevc && p.Video == "hevc" && p.Main8 && p.Width > 0 && p.Height > 0 && p.Width <= 1920 && p.Height <= 1920 && p.FPS > 0 && p.FPS <= 60
}
func probeCopyTracks(ctx context.Context, dir, source, key string) bool {
	return probeSource(ctx, dir, source, key).copyAllowed(false)
}

type codecPolicyKey struct{}

func hevcDelivery(ctx context.Context) bool {
	v, _ := ctx.Value(codecPolicyKey{}).(bool)
	return v && !mp4Delivery(ctx)
}
func deliveryAsset(ctx context.Context, asset string) string {
	return currentDeliveryAsset(asset, hevcDelivery(ctx))
}
func currentDeliveryAsset(asset string, hevc bool) string {
	asset = strings.TrimSuffix(strings.TrimSuffix(asset, "/hevc-main-v1"), "/hevc-main-v2")
	parts := strings.Split(asset, "/")
	if len(parts) >= 2 {
		codec := parts[len(parts)-2]
		if strings.Contains(codec, "264") || strings.Contains(codec, "avc") {
			return asset
		}
	}
	if hevc {
		return asset + "/hevc-main-v2"
	}
	return asset
}
