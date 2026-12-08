package main

import (
	"context"
	"errors"
	"fmt"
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

const maxMediaBytes = 512 << 20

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
	stream, err := selectPlayback(pb, requestedQuality(ctx))
	if err != nil {
		return "", err
	}
	if err = validateMediaPolicy(pb, stream); err != nil {
		return "", err
	}
	if ffmpegPath() == "" {
		return "", errors.New("未找到FFmpeg")
	}
	identity, _ := ctx.Value(mediaIdentityKey{}).(mediaIdentity)
	q, choices, fallback := playbackChoices(pb, requestedQuality(ctx))
	asset := canonicalMediaKey(pb.VideoID, pb.EpisodeID, q, stream.Codec)
	if pb.VideoID == "" && pb.EpisodeID == "" {
		asset = canonicalMediaKey(identity.Series+strconv.Itoa(identity.Episode), "", q, stream.Codec)
	}
	m := a.mediaCoordinator()
	releaseConversion, err := m.acquireConversion(ctx, asset+"/mp4")
	if err != nil {
		return "", err
	}
	defer releaseConversion()
	var input *rangeInput
	var hlsPath string
	var deferReaders []*cachedMedia
	defer func() {
		m.Lock()
		for _, e := range deferReaders {
			e.readers--
		}
		m.Unlock()
	}()
	lookup := func() string {
		for _, e := range m.files {
			if e.evicting || e.record == nil || !e.record.Complete {
				continue
			}
			if e.record.Asset == asset+"/mp4" {
				m.grantLocked(e, a)
				m.confirmDemandLocked(e, a, ctx)
				return e.record.Result.MediaURL
			}
			if e.record.Asset == asset && e.streamErr == nil && hlsPath == "" {
				hlsPath = e.path
				e.readers++
				deferReader := e
				deferReaders = append(deferReaders, deferReader)
			}
		}
		return ""
	}
	m.Lock()
	existing := lookup()
	if existing != "" {
		m.Unlock()
		return existing, nil
	}
	reservation := mediaReservation(pb, stream)
	token := randomToken()
	dir := filepath.Join(m.dir, token)
	if err = os.MkdirAll(dir, 0700); err != nil {
		m.Unlock()
		return "", err
	}
	e := &cachedMedia{owner: a, token: token, path: dir, used: time.Now(), active: true, done: make(chan struct{}), pin: time.Now().Add(90 * time.Second)}
	if err = m.enqueueMediaLocked(e); err != nil {
		m.Unlock()
		_ = os.RemoveAll(dir)
		return "", err
	}
	e.record = &packageRecord{Owner: a.profileID, Key: fmt.Sprintf("%s/%d/%s/mp4", identity.Series, identity.Episode, q), Asset: asset + "/mp4", Used: e.used, Result: inspection{SeriesID: identity.Series, CurrentEpisode: identity.Episode, MediaURL: "/api/media/" + token, MediaType: "mp4", DurationSeconds: pb.DurationSeconds, Quality: q, Qualities: choices, Fallback: fallback, State: "media_ready", Notes: []string{}}}
	work, cancel := context.WithCancel(ctx)
	e.cancel = cancel
	m.files[token] = e
	m.transferReservationLocked(ctx)
	m.grantLocked(e, a)
	m.confirmDemandLocked(e, a, ctx)
	m.Unlock()
	success := false
	defer func() {
		cancel()
		size := packageSize(dir)
		m.Lock()
		e.active = false
		e.queued = false
		e.size = size
		if success {
			e.record.Complete = true
			m.persistEntryLocked(e)
		} else {
			e.streamErr = errors.New("备用播放准备失败")
			e.pin = time.Time{}
		}
		close(e.done)
		m.Unlock()
	}()
	if hlsPath == "" {
		var releaseInput func()
		input, releaseInput, err = a.sharedInput(ctx, asset, "", stream.URL)
		if err != nil {
			return "", err
		}
		defer releaseInput()
	}
	source := filepath.Join(hlsPath, "index.m3u8")
	copyTracks := hlsPath != ""
	var key string
	var closeProxy func()
	if !copyTracks {
		proxy := input.server()
		closeProxy = proxy.Close
		defer closeProxy()
		source = proxy.URL
		if pb.Protected {
			k, err := sdk.ContentKey(pb)
			if err != nil {
				return "", errors.New("媒体材料无法处理")
			}
			key = k.Hex
		}
		copyTracks = probeCopyTracks(work, input.dir, source, key)
	}
	release, err := m.acquireProcessing(work, copyTracks, func() int { m.Lock(); defer m.Unlock(); return m.entryPriorityLocked(e) })
	if err != nil {
		return "", err
	}
	defer release()
	m.Lock()
	admissionErr := m.beginProductionLocked(work, e, reservation)
	if admissionErr == nil {
		if copyTracks {
			m.metrics.RemuxStarts++
		} else {
			m.metrics.TranscodeStarts++
		}
	}
	m.Unlock()
	if admissionErr != nil {
		return "", admissionErr
	}
	out := filepath.Join(dir, "output.mp4")
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-protocol_whitelist", "file,http,tcp,crypto"}
	if key != "" {
		args = append(args, "-decryption_key", key)
	}
	args = append(args, "-i", source, "-map", "0:v:0", "-map", "0:a:0?")
	if copyTracks {
		args = append(args, "-c", "copy")
	} else {
		args = append(args, transcodeOptions()...)
	}
	args = append(args, "-movflags", "+faststart", "-fs", strconv.FormatInt(maxPackageBytes/2, 10), out)
	reportPreparation(ctx, "processing")
	if err = exec.CommandContext(work, ffmpegPath(), args...).Run(); err != nil {
		return "", errors.New("备用视频处理失败")
	}
	info, _ := exec.CommandContext(work, ffmpegPath(), "-hide_banner", "-i", out).CombinedOutput()
	if pb.DurationSeconds > 0 && !completeMP4Duration(string(info), pb.DurationSeconds) {
		return "", errors.New("备用视频未完整生成，拒绝交付截断文件")
	}
	success = true
	return e.record.Result.MediaURL, nil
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
	http.ServeContent(newIdleDeadlineWriter(w, 60*time.Second), r, "episode.mp4", stat.ModTime(), f)
}

type idleDeadlineWriter struct {
	http.ResponseWriter
	controller *http.ResponseController
	timeout    time.Duration
}

func newIdleDeadlineWriter(w http.ResponseWriter, timeout time.Duration) *idleDeadlineWriter {
	iw := &idleDeadlineWriter{ResponseWriter: w, controller: http.NewResponseController(w), timeout: timeout}
	iw.extend()
	return iw
}
func (w *idleDeadlineWriter) extend() {
	_ = w.controller.SetWriteDeadline(time.Now().Add(w.timeout))
}
func (w *idleDeadlineWriter) Write(p []byte) (int, error) {
	w.extend()
	n, err := w.ResponseWriter.Write(p)
	if n > 0 {
		w.extend()
	}
	return n, err
}
func (w *idleDeadlineWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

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
