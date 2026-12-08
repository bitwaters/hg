package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"github.com/beilunyang/openhongguo/sdk"
	"github.com/beilunyang/openhongguo/sdk/model"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

func (a *adapter) prepareStream(ctx context.Context, pb *model.Playback) (string, error) {
	identity, ok := ctx.Value(mediaIdentityKey{}).(mediaIdentity)
	if !ok {
		return "", errors.New("媒体身份缺失")
	}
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
	q, choices, fallback := playbackChoices(pb, requestedQuality(ctx))
	cacheQ := q
	if hevcDelivery(ctx) {
		cacheQ += "~hevc2"
	}
	key := fmt.Sprintf("%s/%d/%s", identity.Series, identity.Episode, cacheQ)
	asset := canonicalMediaKey(pb.VideoID, pb.EpisodeID, q, stream.Codec)
	if pb.VideoID == "" && pb.EpisodeID == "" {
		asset = canonicalMediaKey(identity.Series+fmt.Sprint(identity.Episode), "", q, stream.Codec)
	}
	asset = deliveryAsset(ctx, asset)
	if expected, _ := ctx.Value(expectedAssetKey{}).(string); expected != "" && expected != asset {
		return "", errors.New("官方媒体身份已变化，请重新准备")
	}
	m := a.mediaCoordinator()
	m.Lock()
	var entry *cachedMedia
	for _, e := range m.files {
		if e.evicting || e.record == nil {
			continue
		}
		match := e.record.Asset == asset || e.owner == a && e.record.Asset == "" && e.record.Key == key
		if !match {
			continue
		}
		if e.active && e.abandoned && e.done != nil {
			done := e.done
			m.Unlock()
			select {
			case <-done:
				return a.prepareStream(ctx, pb)
			case <-ctx.Done():
				return "", ctx.Err()
			}
		}
		if e.streamErr == nil && e.active && !validFirstSegment(e.path) && e.ready != nil {
			m.grantLocked(e, a)
			m.confirmDemandLocked(e, a, ctx)
			if prefixSeconds(ctx) == 0 {
				e.wantFull = true
			}
			bg, _ := ctx.Value(backgroundKey{}).(bool)
			if !bg {
				e.background = false
				m.markDemandLocked(e, a)
			}
			m.Unlock()
			return a.waitStream(ctx, e)

		}
		if e.streamErr == nil && (e.record.Complete || e.active || e.record.PrefixSeconds > 0) && validFirstSegment(e.path) {
			m.grantLocked(e, a)
			m.confirmDemandLocked(e, a, ctx)
			if e.owner != a {
				m.metrics.SharedHits++
			}
			bg, _ := ctx.Value(backgroundKey{}).(bool)
			if bg && !e.active && !e.record.Complete && prefixSeconds(ctx) > 0 && !e.watched(time.Now()) {
				e.background = true
			}
			if !bg {
				m.markDemandLocked(e, a)
				e.background = false
			}
			if prefixSeconds(ctx) == 0 {
				e.wantFull = true
			}
			if e.record.Complete || e.active || prefixSeconds(ctx) > 0 {
				if !bg && e.record.Complete {
					m.metrics.CompleteCacheHits++
				}
				m.Unlock()
				return a.waitStream(ctx, e)
			}
			m.metrics.Promotions++
			entry = e
			break
		}
		if !e.active && e.readers == 0 && len(e.leases) == 0 {
			entry = e
			break
		}
	}
	if entry != nil && entry.streamErr != nil {
		old := entry
		token := randomToken()
		dir := filepath.Join(m.dir, token)
		if err = os.MkdirAll(dir, 0700); err != nil {
			m.Unlock()
			return "", err
		}
		if _, statErr := os.Stat(filepath.Join(old.path, "input")); statErr == nil {
			if err = os.Rename(filepath.Join(old.path, "input"), filepath.Join(dir, "input")); err != nil {
				_ = os.RemoveAll(dir)
				m.Unlock()
				return "", err
			}
		}
		old.pin = time.Time{}
		m.removeLocked(old)
		entry = &cachedMedia{owner: a, token: token, path: dir, used: time.Now()}
		m.files[token] = entry
	}
	if entry == nil {
		token := randomToken()
		dir := filepath.Join(m.dir, token)
		if err = os.MkdirAll(dir, 0700); err != nil {
			m.Unlock()
			return "", err
		}
		entry = &cachedMedia{owner: a, token: token, path: dir, used: time.Now()}
		m.files[token] = entry
	}
	if entry.record == nil {
		entry.record = &packageRecord{Owner: a.profileID, Key: key, Asset: asset, Used: entry.used, Result: inspection{SeriesID: identity.Series, CurrentEpisode: identity.Episode, State: "media_ready", MediaURL: "/api/media/" + entry.token + "/index.m3u8", MediaType: "hls", DurationSeconds: pb.DurationSeconds, Quality: q, Qualities: choices, Fallback: fallback, Notes: []string{}}}
	}
	entry.resume = func(work context.Context) error {
		return a.resumeOfficial(work, identity, asset, entry.record.Result.MediaURL, q)
	}

	entry.record.Asset = asset
	entry.pin = time.Now().Add(90 * time.Second)
	if err = m.enqueueMediaLocked(entry); err != nil {
		if entry.size == 0 {
			delete(m.files, entry.token)
			_ = os.RemoveAll(entry.path)
		}
		m.Unlock()
		return "", err
	}
	m.grantLocked(entry, a)
	entry.record.Popular = entry.record.Popular || popularDelivery(ctx)
	m.transferReservationLocked(ctx)
	entry.active = true
	entry.abandoned = false
	watch, _ := ctx.Value(watchKey{}).(string)
	entry.managed = profilePattern.MatchString(watch)
	m.confirmDemandLocked(entry, a, ctx)
	entry.wantFull = prefixSeconds(ctx) == 0
	entry.background, _ = ctx.Value(backgroundKey{}).(bool)
	entry.nextDemand = nextDemand(ctx)
	entry.watch, _ = ctx.Value(watchKey{}).(string)
	if !entry.background {
		m.markDemandLocked(entry, a)
	}
	entry.requestKey = fmt.Sprintf("%s/%s/%d/%s", a.profileID, officialOrigin+"/player/"+identity.Series, identity.Episode, playbackCacheQuality(ctx))
	if job := m.jobs[entry.requestKey+"/prefix"]; job != nil && !job.bg {
		entry.wantFull = true
		entry.background = false
		m.markDemandLocked(entry, a)
	}
	if job := m.jobs[entry.requestKey]; job != nil && !job.bg {
		entry.wantFull = true
		entry.background = false
	}
	entry.streamErr = nil
	entry.pin = time.Now().Add(90 * time.Second)
	producer, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
	entry.cancel = cancel
	entry.done = make(chan struct{})
	done := entry.done
	_, recordErr := os.Stat(filepath.Join(entry.path, "record.json"))
	if os.IsNotExist(recordErr) {
		err = writePackage(entry.path, *entry.record)
	}
	if err != nil {
		entry.active = false
		cancel()
		close(done)
		m.Unlock()
		return "", err
	}
	ready := make(chan struct{})
	entry.readable = make(chan struct{})
	entry.ready = ready
	alreadyReady := validFirstSegment(entry.path)
	if alreadyReady {
		close(entry.readable)
	}
	m.reconcileDemandsLocked()
	entry.produced = playlistSeconds(readPlaylist(entry.path))
	m.Unlock()
	go a.produceStream(producer, cancel, entry, pb, stream, prefixSeconds(ctx), ready, false)
	reportPreparation(ctx, "processing")
	return a.waitStream(ctx, entry)
}

// Closed segments are immutable. A continuation generation must reproduce every
// already published byte before its manifest is allowed to extend the timeline.
func publishSegments(stage, dest string, verified map[string]bool, safeTail ...bool) (string, error) {
	b, err := os.ReadFile(filepath.Join(stage, "index.m3u8"))
	if os.IsNotExist(err) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	playlist := string(b)
	merged := map[string][]byte{}
	if len(safeTail) > 0 && safeTail[0] {
		playlist, merged, err = terminalPublication(stage, playlist)
		if err != nil || playlist == "" {
			return "", err
		}
		b = []byte(playlist)
	}
	names := []string{"init.mp4"}
	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			if !segmentName.MatchString(line) {
				return "", errors.New("无效的分段名称")
			}
			names = append(names, line)
		}
	}
	old, _ := os.ReadFile(filepath.Join(dest, "index.m3u8"))
	oldNames := []string{}
	for _, line := range strings.Split(string(old), "\n") {
		if segmentName.MatchString(line) && strings.HasSuffix(line, ".m4s") {
			oldNames = append(oldNames, line)
		}
	}
	if len(names)-1 < len(oldNames) {
		return "", nil
	}
	for _, name := range names {
		if verified[name] {
			continue
		}
		data, e := os.ReadFile(filepath.Join(stage, name))
		if merged[name] != nil {
			data = merged[name]
			e = nil
		}
		if e != nil {
			return "", e
		}
		existing, e := os.ReadFile(filepath.Join(dest, name))
		if e == nil {
			if !bytes.Equal(existing, data) {
				return "", errors.New("首段时间轴校验失败，需要重新准备")
			}
		} else if os.IsNotExist(e) {
			if e = os.WriteFile(filepath.Join(dest, name+".part"), data, 0600); e != nil {
				return "", e
			}
			if e = os.Rename(filepath.Join(dest, name+".part"), filepath.Join(dest, name)); e != nil {
				return "", e
			}
		} else {
			return "", e
		}
		verified[name] = true
	}
	if bytes.Equal(old, b) {
		return playlist, nil
	}
	if err = os.WriteFile(filepath.Join(dest, "index.m3u8.part"), b, 0600); err != nil {
		return "", err
	}
	if err = os.Rename(filepath.Join(dest, "index.m3u8.part"), filepath.Join(dest, "index.m3u8")); err != nil {
		return "", err
	}
	return playlist, nil
}
func playlistSeconds(s string) float64 {
	total := 0.0
	for _, line := range strings.Split(s, "\n") {
		if strings.HasPrefix(line, "#EXTINF:") {
			n, _ := strconv.ParseFloat(strings.Split(strings.TrimPrefix(line, "#EXTINF:"), ",")[0], 64)
			total += n
		}
	}
	return total
}
func (a *adapter) produceStream(ctx context.Context, cancel context.CancelFunc, entry *cachedMedia, pb *model.Playback, stream model.Stream, seconds int, ready chan struct{}, readyOnce bool) {
	m := a.mediaCoordinator()
	start := time.Now()
	var releaseSource func()
	defer func() {
		if releaseSource != nil {
			releaseSource()
		}
	}()
	var productionErr error
	complete := false
	prefixReady := false
	stage := filepath.Join(entry.path, "work")
	defer func() {
		cancel()
		_ = os.RemoveAll(stage)
		m.Lock()
		entry.active = false
		entry.queued = false
		if entry.abandoned && validFirstSegment(entry.path) && !complete {
			prefixReady = true
			productionErr = nil
		}
		entry.streamErr = productionErr
		if complete {
			m.metrics.CompletedProductions++
			m.metrics.ProductionMS += time.Since(start).Milliseconds()
			m.metrics.ProducedMediaMS += int64(entry.produced * 1000)
			entry.record.Complete = true
			entry.record.PrefixSeconds = 0
			// Shared validated source blocks expire through input maintenance.
		} else if prefixReady {
			entry.record.Complete = false
			entry.record.PrefixSeconds = max(1, int(playlistSeconds(readPlaylist(entry.path))))
			m.metrics.PrefixReady++
		}
		if productionErr != nil {
			m.metrics.ProductionErrors++
			if !readyOnce {
				entry.pin = time.Time{}
			}
			for owner := range entry.grants {
				owner.mediaMu.Lock()
				delete(owner.mediaFiles, entry.token)
				for k, v := range owner.guestResults {
					if strings.Contains(v.MediaURL, "/"+entry.token+"/") {
						delete(owner.guestResults, k)
					}
				}
				owner.mediaMu.Unlock()
			}
		}
		entry.record.CompleteMS = time.Since(start).Milliseconds()
		entry.size = packageSize(entry.path)
		m.persistEntryLocked(entry)
		close(entry.done)
		m.Unlock()
	}()
	codec := strings.ToLower(stream.Codec)
	copyTracks := strings.Contains(codec, "264") || strings.Contains(codec, "avc")
	var keyHex string
	if pb.Protected {
		k, e := sdk.ContentKey(pb)
		if e != nil {
			productionErr = errors.New("媒体材料无法处理")
			return
		}
		keyHex = k.Hex
	}
	input, releaseInput, err := a.sharedInput(ctx, entry.record.Asset, entry.path, stream.URL)
	if err != nil {
		productionErr = err
		return
	}
	releaseSource = releaseInput

	input.observe = func(n int64, reused bool) {
		m.Lock()
		if reused {
			m.metrics.InputReusedBytes += n
		} else {
			m.metrics.InputDownloadedBytes += n
		}
		m.Unlock()
	}
	m.Lock()
	prepareNext := entry.nextDemand
	m.Unlock()
	if prepareNext {
		for _, block := range []int64{0, min(int64(1), (input.size-1)/inputBlockSize), (input.size - 1) / inputBlockSize} {
			if _, err := input.block(block); err != nil {
				productionErr = err
				return
			}
		}
	}
	proxy := input.server()
	defer proxy.Close()
	probeCtx, probeCancel := context.WithTimeout(ctx, 45*time.Second)
	probe := probeSource(probeCtx, input.dir, proxy.URL, keyHex)
	probeErr := probeCtx.Err()
	probeCancel()
	if probeErr != nil && probe.Video == "" {
		productionErr = &capacityError{"source_timeout", "源视频探测超时，请稍后重试"}
		return
	}
	copyTracks = probe.copyAllowed(isHEVCAsset(entry.record.Asset))
	for {
		m.Lock()
		entry.record.Result.OutputCodec = "h264"
		if copyTracks {
			entry.record.Result.OutputCodec = probe.Video
		}
		m.Unlock()
		_ = os.RemoveAll(stage)
		if productionErr = os.MkdirAll(stage, 0700); productionErr != nil {
			return
		}
		queueCtx, queueCancel := context.WithTimeout(ctx, 180*time.Second)
		release, acquireErr := m.acquireProcessing(queueCtx, copyTracks, func() int {
			m.Lock()
			defer m.Unlock()
			return m.entryPriorityLocked(entry)
		})
		queueCancel()
		if acquireErr != nil {
			productionErr = acquireErr
			if ctx.Err() == nil {
				productionErr = &capacityError{"queue_timeout", "等待视频生产超时，请稍后重试"}
			}
			return
		}
		m.Lock()
		desired := max(entry.size, max(mediaReservation(pb, stream), min(maxPackageBytes, input.size*2+8<<20)))
		admissionErr := m.beginProductionLocked(ctx, entry, desired)
		if admissionErr == nil {
			if copyTracks {
				m.metrics.RemuxStarts++
			} else {
				m.metrics.TranscodeStarts++
			}
		}
		m.Unlock()
		if admissionErr != nil {
			release()
			productionErr = admissionErr
			return
		}
		runCtx, stop := context.WithTimeout(ctx, 5*time.Minute)
		args := []string{"-hide_banner", "-loglevel", "error", "-nostdin", "-y", "-protocol_whitelist", "file,http,tcp,crypto", "-rw_timeout", "30000000"}
		if keyHex != "" {
			args = append(args, "-decryption_key", keyHex)
		}
		args = append(args, "-i", proxy.URL, "-map", "0:v:0", "-map", "0:a:0?")
		if copyTracks {
			args = append(args, "-c", "copy")
			if probe.Video == "hevc" {
				args = append(args, "-tag:v", "hvc1")
			}
		} else {
			args = append(args, transcodeOptions()...)
		}
		args = append(args, "-f", "hls", "-hls_time", "2", "-hls_list_size", "0", "-hls_playlist_type", "event", "-hls_segment_type", "fmp4", "-hls_fmp4_init_filename", "init.mp4", "-hls_flags", "temp_file+independent_segments", "-hls_segment_filename", filepath.Join(stage, "seg%06d.m4s"), filepath.Join(stage, "index.m3u8"))
		cmd := exec.CommandContext(runCtx, ffmpegPath(), args...)
		err = cmd.Start()
		if err != nil {
			stop()
			release()
			productionErr = err
			return
		}
		finished := make(chan error, 1)
		go func() { finished <- cmd.Wait() }()
		ticker := time.NewTicker(80 * time.Millisecond)
		verified := map[string]bool{}
		lastPublished := ""
		stoppedPrefix := false
		lastSizeCheck := time.Time{}
		running := true
		for running {
			select {
			case err = <-finished:
				running = false
			case <-ticker.C:
				if time.Since(lastSizeCheck) >= time.Second {
					lastSizeCheck = time.Now()
					if packageSize(stage) > maxPackageBytes/2 {
						stop()
						productionErr = errors.New("单集缓存超出预留空间")
					}
				}
				if productionErr == nil {
					playlist, e := publishSegments(stage, entry.path, verified, copyTracks && probe.Video == "hevc")
					if e != nil {
						productionErr = e
						stop()
					} else if playlist != "" && playlist != lastPublished {
						lastPublished = playlist
						m.Lock()
						entry.produced = playlistSeconds(playlist)
						if validFirstSegment(entry.path) {
							signalReadable(entry)
						}
						if !readyOnce && validFirstSegment(entry.path) && (seconds > 0 && !entry.wantFull || startupReady(playlistSeconds(playlist), time.Since(start).Seconds(), pb.DurationSeconds, strings.Contains(playlist, "#EXT-X-ENDLIST"))) {
							readyOnce = true
							entry.record.FirstMS = time.Since(start).Milliseconds()
							close(ready)
						}
						wantFull := entry.wantFull
						m.Unlock()
						if seconds > 0 && !wantFull && playlistSeconds(playlist) >= float64(seconds) && !strings.Contains(playlist, "#EXT-X-ENDLIST") {
							stoppedPrefix = true
							prefixReady = true
							stop()
							err = <-finished
							running = false
						}
					}
				}
			}
		}
		ticker.Stop()
		stop()
		release()
		if productionErr != nil {
			return
		}
		if stoppedPrefix {
			m.Lock()
			wantFull := entry.wantFull
			if wantFull {
				m.metrics.Promotions++
			}
			m.Unlock()
			if wantFull {
				seconds = 0
				continue
			}
			return
		}
		if err != nil {
			if copyTracks && !readyOnce && ctx.Err() == nil {
				copyTracks = false
				continue
			}
			productionErr = err
			if ctx.Err() != nil {
				productionErr = ctx.Err()
			}
			return
		}
		playlist, e := publishSegments(stage, entry.path, verified, copyTracks && probe.Video == "hevc")
		if e != nil {
			productionErr = e
			return
		}
		duration := playlistSeconds(playlist)
		if duration > maxMediaDuration+1 || pb.DurationSeconds > 0 && duration+3 < float64(pb.DurationSeconds) {
			productionErr = errors.New("视频时长校验失败，拒绝截断内容")
			return
		}
		if !validFirstSegment(entry.path) || !strings.Contains(playlist, "#EXT-X-ENDLIST") || !validPackageSegments(entry.path, playlist) {
			productionErr = errors.New("分段列表未完整生成")
			return
		}
		m.Lock()
		entry.produced = playlistSeconds(playlist)
		signalReadable(entry)
		if !readyOnce {
			readyOnce = true
			entry.record.FirstMS = time.Since(start).Milliseconds()
			close(ready)
		}
		m.Unlock()
		complete = true
		return
	}
}
func readPlaylist(dir string) string {
	b, _ := os.ReadFile(filepath.Join(dir, "index.m3u8"))
	return string(b)
}

// Refresh official access and signed URLs before extending an existing timeline.
func (a *adapter) resumeOfficial(work context.Context, identity mediaIdentity, asset, url, q string) error {
	work = context.WithValue(work, qualityKey{}, q)
	work = context.WithValue(work, expectedAssetKey{}, asset)
	work = context.WithValue(work, codecPolicyKey{}, isHEVCAsset(asset))
	var result *inspection
	var err error
	if a.prepare != nil {
		result, err = a.prepare(work, identity.Series, identity.Episode)
	} else {
		result, err = a.inspectGuestRaw(work, identity.Series, identity.Episode)
	}
	if err != nil {
		return err
	}
	if result == nil || result.State != "media_ready" || result.MediaURL != url {
		return errors.New("首段续播需要重新准备，请重试")
	}
	return nil
}
