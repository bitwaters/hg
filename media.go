package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/beilunyang/openhongguo/sdk"
	"github.com/beilunyang/openhongguo/sdk/model"
)

const maxMediaBytes = 80 << 20

func ffmpegPath() string {
	if p := os.Getenv("FFMPEG"); p != "" {
		return p
	}
	if p, err := exec.LookPath("ffmpeg"); err == nil {
		return p
	}
	if p, err := filepath.Abs(filepath.Join(".cache", "tools", "ffmpeg")); err == nil {
		if s, e := os.Stat(p); e == nil && !s.IsDir() && s.Mode()&0111 != 0 {
			return p
		}
	}
	return ""
}
func allowedCDN(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.User == nil && u.Port() == "" && strings.HasSuffix(u.Hostname(), ".qznovelvod.com")
}
func (a *adapter) prepareMP4(ctx context.Context, pb *model.Playback) (string, error) {
	m := a.mediaCoordinator()
	// The rare legacy fallback shares the CPU/network budget with HLS producers.
	rank := 0
	if bg, _ := ctx.Value(backgroundKey{}).(bool); bg {
		rank = 2
		if nextDemand(ctx) {
			rank = 1
		}
	}
	release, err := m.acquireProcessing(ctx, false, func() int { return rank })
	if err != nil {
		return "", err
	}
	defer release()
	select {
	case m.network <- struct{}{}:
		defer func() { <-m.network }()
	case <-ctx.Done():
		return "", ctx.Err()
	}
	bin := ffmpegPath()
	if bin == "" {
		return "", errors.New("已取得播放模型，但未找到 FFmpeg。请安装 FFmpeg 或设置 FFMPEG 为可执行文件路径。")
	}
	stream, err := selectPlayback(pb, requestedQuality(ctx))
	if err != nil {
		return "", errors.New("播放模型没有可用视频流")
	}
	u, err := url.Parse(stream.URL)
	if err != nil || !allowedCDN(u) || stream.HLS || stream.Dash || pb.AudioURL != "" {
		return "", errors.New("当前最小框架仅支持已核实官方 CDN 的单文件 MP4 流")
	}
	var key string
	if pb.Protected {
		k, e := sdk.ContentKey(pb)
		if e != nil {
			return "", errors.New("SDK 无法处理当前播放模型的加密材料")
		}
		key = k.Hex
	}
	dir := filepath.Join(".cache", "media")
	if err = os.MkdirAll(dir, 0700); err != nil {
		return "", errors.New("无法创建媒体缓存")
	}
	in, err := os.CreateTemp(dir, "input-*.mp4")
	if err != nil {
		return "", errors.New("无法创建媒体临时文件")
	}
	defer os.Remove(in.Name())
	defer in.Close()
	client := &http.Client{Timeout: 50 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !allowedCDN(req.URL) {
			return errors.New("CDN 重定向不在已核实域名范围内")
		}
		return nil
	}}
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, stream.URL, nil)
	reportPreparation(ctx, "downloading")
	res, err := client.Do(req)
	if err != nil {
		return "", errors.New("官方 CDN 视频下载失败")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return "", errors.New("官方 CDN 拒绝视频下载")
	}
	if res.ContentLength > maxMediaBytes {
		return "", errors.New("视频超过 80 MiB 验证上限")
	}
	counter := &downloadCounter{ctx: ctx, total: res.ContentLength}
	n, err := io.Copy(in, io.TeeReader(io.LimitReader(res.Body, maxMediaBytes+1), counter))
	if err != nil {
		return "", errors.New("读取 CDN 视频失败")
	}
	if n > maxMediaBytes {
		return "", errors.New("视频超过 80 MiB 验证上限")
	}
	counter.report()
	if err = in.Close(); err != nil {
		return "", errors.New("媒体临时文件写入失败")
	}
	token := randomToken()
	out := filepath.Join(dir, token+".mp4")
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-protocol_whitelist", "file,pipe,crypto"}
	if key != "" {
		args = append(args, "-decryption_key", key)
	}
	args = append(args, "-i", in.Name(), "-map", "0:v:0", "-map", "0:a:0?", "-t", "600")
	baseArgs := append([]string{}, args...)
	probeArgs := []string{"-hide_banner", "-nostdin"}
	if key != "" {
		probeArgs = append(probeArgs, "-decryption_key", key)
	}
	probeArgs = append(probeArgs, "-i", in.Name())
	probe, _ := exec.CommandContext(ctx, bin, probeArgs...).CombinedOutput()
	metadata := string(probe)
	copyTracks := strings.Contains(metadata, "Video: h264") && !strings.Contains(metadata, "10le") && !strings.Contains(metadata, "12le") && (!strings.Contains(metadata, "Audio:") || strings.Contains(metadata, "Audio: aac"))
	if copyTracks {
		args = append(args, "-c", "copy")
	} else {
		args = append(args, transcodeOptions()...)
	}
	args = append(args, "-movflags", "+faststart", "-fs", "83886080", out)
	// Do not log argv or stderr: media processors can repeat signed URLs or key material.
	cmd := exec.CommandContext(ctx, bin, args...)
	reportPreparation(ctx, "processing")
	err = cmd.Run()
	if err != nil && copyTracks && ctx.Err() == nil {
		args = append(append(append([]string{}, baseArgs...), transcodeOptions()...), "-movflags", "+faststart", "-fs", "83886080", out)
		err = exec.CommandContext(ctx, bin, args...).Run()
	}
	if err != nil {
		os.Remove(out)
		return "", errors.New("本地视频处理失败（FFmpeg）；请确认二进制及编码支持，或重试")
	}
	if pb.DurationSeconds > 0 {
		info, _ := exec.CommandContext(ctx, bin, "-hide_banner", "-i", out).CombinedOutput()
		if !completeMP4Duration(string(info), min(pb.DurationSeconds, 600)) {
			_ = os.Remove(out)
			return "", errors.New("备用视频未完整生成，拒绝交付截断文件")
		}
	}
	if err = os.Chmod(out, 0600); err != nil {
		os.Remove(out)
		return "", errors.New("无法设置媒体缓存权限")
	}
	if err = a.registerMedia(token, out); err != nil {
		os.Remove(out)
		return "", errors.New("缓存登记失败")
	}
	return "/api/media/" + token, nil
}
func (a *adapter) serveMedia(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "只支持 GET/HEAD", 405)
		return
	}
	token := strings.TrimPrefix(r.URL.Path, "/api/media/")
	if parts := strings.Split(token, "/"); len(parts) == 2 {
		a.serveSegment(w, r, parts[0], parts[1])
		return
	}
	m := a.mediaCoordinator()
	m.Lock()
	entry := m.files[token]
	if entry != nil {
		if entry.evicting || !entry.authorized(a) {
			m.Unlock()
			http.NotFound(w, r)
			return
		}
		entry.readers++
		defer func() { m.Lock(); entry.readers--; m.Unlock() }()
	}
	a.mediaMu.Lock()
	path := a.mediaFiles[token]
	var f *os.File
	var err error
	if path != "" {
		f, err = os.Open(path)
	}
	a.mediaMu.Unlock()
	m.Unlock()
	if f == nil || err != nil {
		http.Error(w, "媒体未准备或已过期，请重新检查该分集", 404)
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err == nil && stat.IsDir() {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		http.Error(w, "读取媒体失败", 500)
		return
	}
	w.Header().Set("Content-Type", "video/mp4")
	http.ServeContent(w, r, "episode.mp4", stat.ModTime(), f)
}

var outputDuration = regexp.MustCompile(`Duration: ([0-9]+):([0-9]+):([0-9.]+)`)

func completeMP4Duration(metadata string, expected int) bool {
	m := outputDuration.FindStringSubmatch(metadata)
	if len(m) != 4 {
		return false
	}
	h, _ := strconv.ParseFloat(m[1], 64)
	minutes, _ := strconv.ParseFloat(m[2], 64)
	seconds, _ := strconv.ParseFloat(m[3], 64)
	return h*3600+minutes*60+seconds >= float64(expected)-3
}
