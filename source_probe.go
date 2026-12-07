package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Only compatibility decisions are persisted; URLs and decryption material
// remain in memory. The validated input store invalidates this with its bytes.
func probeCopyTracks(ctx context.Context, dir, source, key string) bool {
	path := filepath.Join(dir, "copy-tracks")
	if b, err := os.ReadFile(path); err == nil {
		return string(b) == "yes"
	}
	args := []string{"-hide_banner", "-nostdin", "-protocol_whitelist", "file,http,tcp,crypto"}
	if key != "" {
		args = append(args, "-decryption_key", key)
	}
	args = append(args, "-i", source)
	info, _ := exec.CommandContext(ctx, ffmpegPath(), args...).CombinedOutput()
	metadata := string(info)
	copyTracks := strings.Contains(metadata, "Video: h264") && !strings.Contains(metadata, "10le") && !strings.Contains(metadata, "12le") && (!strings.Contains(metadata, "Audio:") || strings.Contains(metadata, "Audio: aac"))
	if ctx.Err() == nil && strings.Contains(metadata, "Video:") {
		value := "no"
		if copyTracks {
			value = "yes"
		}
		_ = os.WriteFile(path, []byte(value), 0600)
	}
	return copyTracks
}
