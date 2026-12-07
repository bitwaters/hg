package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/beilunyang/openhongguo/adapters"
	"github.com/beilunyang/openhongguo/adapters/httptransport"
	"github.com/beilunyang/openhongguo/sdk"
	"github.com/beilunyang/openhongguo/sdk/model"
)

// Persist only the anonymous profile locally. Never expose its IDs or request signatures.
type guestDiagnostic struct {
	SDK              string             `json:"sdk"`
	DeviceRegistered bool               `json:"deviceRegistered"`
	Stage            string             `json:"stage"`
	ErrorCode        string             `json:"errorCode,omitempty"`
	Message          string             `json:"message,omitempty"`
	Requests         []requestTrace     `json:"requests"`
	Streams          []streamDiagnostic `json:"streams,omitempty"`
}
type requestTrace struct {
	Method   string `json:"method"`
	Endpoint string `json:"endpoint"`
	Status   int    `json:"httpStatus"`
	Bytes    int    `json:"bytes"`
}
type streamDiagnostic struct {
	Definition string `json:"definition"`
	Codec      string `json:"codec"`
	Protected  bool   `json:"protected"`
	Host       string `json:"host"`
}
type tracingTransport struct {
	base sdk.Transport
}
type traceContextKey struct{}

func (t tracingTransport) Do(ctx context.Context, req *sdk.Request) (*sdk.Response, error) {
	u, _ := url.Parse(req.URL)
	entry := requestTrace{Method: req.Method, Endpoint: u.Scheme + "://" + u.Host + u.Path}
	res, err := t.base.Do(ctx, req)
	if rows, ok := ctx.Value(seasonEvidenceKey{}).(map[string]model.Season); ok && res != nil {
		captureSeasonEvidence(res.Body, rows)
	}
	if res != nil {
		entry.Status = res.StatusCode
		entry.Bytes = len(res.Body)
	}
	if trace, ok := ctx.Value(traceContextKey{}).(*[]requestTrace); ok {
		*trace = append(*trace, entry)
	}
	return res, err
}

func (a *adapter) guestClient() (*sdk.Client, error) {
	a.sdkOnce.Do(func() {
		profile := a.devicePath()
		if err := os.MkdirAll(filepath.Dir(profile), 0700); err != nil {
			a.sdkError = errors.New("无法创建本地设备目录")
			return
		}
		a.sdkClient, a.sdkError = adapters.NewClient(profile, sdk.Options{RetryAttempts: 1, DeviceResets: sdk.Int(0), Transport: tracingTransport{base: httptransport.New()}})
	})
	return a.sdkClient, a.sdkError
}
func guestError(err error) (string, string) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout", "游客接口请求超时，尚未确认内容可用性。"
	case errors.Is(err, sdk.ErrAnonymousLimited):
		return "anonymous_limited", "官方向当前匿名设备返回空内容；设备注册成功不代表后续播放一定可用。"
	case errors.Is(err, sdk.ErrAuthenticationRequired):
		return "authentication_required", "官方要求账号认证，游客接入无法继续。"
	case errors.Is(err, sdk.ErrSignatureRejected):
		return "signature_rejected", "官方拒绝了当前 SDK 的请求签名。"
	case errors.Is(err, sdk.ErrRateLimited):
		return "rate_limited", "官方限流，本次检查已停止。"
	case errors.Is(err, sdk.ErrChallengeRequired):
		return "challenge_required", "官方要求额外验证，本次检查已停止。"
	case errors.Is(err, sdk.ErrDeviceRejected):
		return "device_rejected", "官方拒绝当前匿名设备，本次检查已停止。"
	case errors.Is(err, sdk.ErrTransport):
		return "network_error", "游客通道网络请求失败。"
	case errors.Is(err, sdk.ErrContentUnavailable):
		return "content_unavailable", "当前内容不存在、已下架或不可访问。"
	default:
		return "upstream_error", "游客接口未返回可用数据；请查看脱敏请求记录。"
	}
}

func (a *adapter) inspectGuest(input string, number int) (*inspection, error) {
	return a.inspectGuestContext(context.Background(), input, number)
}
func (a *adapter) inspectGuestRaw(parent context.Context, input string, number int) (*inspection, error) {
	page, err := canonicalPage(input)
	if err != nil {
		return nil, err
	}
	u, _ := url.Parse(page)
	m := pagePath.FindStringSubmatch(u.Path)
	seriesID := m[1]
	if _, upcoming := a.cachedCatalog("upcoming:" + seriesID); upcoming {
		return nil, errors.New("本季官方标记为即将上线，暂不能播放")
	}
	if number < 1 || number > 5000 {
		return nil, errors.New("分集序号必须为 1–5000")
	}
	ctx, cancel := context.WithTimeout(parent, 140*time.Second)
	defer cancel()
	reportPreparation(ctx, "queued")
	a.playOnce.Do(func() { a.playSlot = make(chan struct{}, 1) })
	slotHeld := false
	select {
	case a.playSlot <- struct{}{}:
		slotHeld = true
		defer func() {
			if slotHeld {
				<-a.playSlot
			}
		}()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	cacheKey := fmt.Sprintf("%s/%d/%s", seriesID, number, playbackCacheQuality(ctx))
	g := &guestDiagnostic{SDK: "openhongguo v0.4.1", Stage: "device_registration", Requests: []requestTrace{}}
	ctx = context.WithValue(ctx, traceContextKey{}, &g.Requests)
	r := &inspection{Channel: "guest", SourceURL: page, CheckedAt: time.Now().UTC().Format(time.RFC3339), SeriesID: seriesID, Title: "游客设备验证", State: "guest_error", Episodes: []episode{}, Notes: []string{"使用非官方开源 SDK 访问红果官方客户端接口。", "仅注册并复用一台匿名设备，不自动轮换；请求记录不含设备 ID、签名或密钥。"}, Guest: g}
	profile := a.devicePath()
	if err = os.MkdirAll(filepath.Dir(profile), 0700); err != nil {
		return nil, errors.New("无法创建本地设备目录")
	}
	client, err := a.guestClient()
	if err != nil {
		return nil, errors.New("匿名 SDK 初始化失败")
	}
	fail := func(err error) (*inspection, error) {
		g.ErrorCode, g.Message = guestError(err)
		g.DeviceRegistered = validDeviceProfile(profile)
		r.Notes = append(r.Notes, g.Message)
		return r, nil
	}
	// A batch of one returns details and episodes in one request.
	reportPreparation(ctx, "metadata")
	items, err := a.playbackMetadata(ctx, client, seriesID)
	g.DeviceRegistered = validDeviceProfile(profile)
	if err != nil {
		return fail(err)
	}
	g.Stage = "episode_list"
	if len(items) == 0 || items[0].Series == nil {
		return fail(sdk.ErrContentUnavailable)
	}
	d := items[0]
	r.Title = d.Series.Title
	r.Intro = d.Series.Description
	r.Total = d.Series.EpisodeCount
	r.Cover = d.Series.CoverURL
	if r.Total < 0 || r.Total > 5000 || len(d.Episodes) > 5000 {
		return nil, errors.New("官方返回的分集数量超出验证范围")
	}
	for _, e := range d.Episodes {
		state := "unavailable"
		if e.Playable {
			state = "listed"
			r.Accessible++
		}
		r.Episodes = append(r.Episodes, episode{Number: e.Number, ID: e.ID, State: state})
		if e.Number == number {
			r.CurrentID = e.ID
			r.CurrentEpisode = number
		}
	}
	r.Notes = append(r.Notes, fmt.Sprintf("游客接口返回 %d 个分集；当前检查第 %d 集。", len(r.Episodes), number))
	if r.CurrentID == "" {
		return fail(sdk.ErrContentUnavailable)
	}
	for _, e := range r.Episodes {
		if e.ID == r.CurrentID && e.State != "listed" {
			return fail(sdk.ErrContentUnavailable)
		}
	}
	g.Stage = "playback"
	reportPreparation(ctx, "resolving")
	pb, err := client.ResolvePlayback(ctx, r.CurrentID, sdk.PlaybackOptions{})
	if err != nil && !errors.Is(err, sdk.ErrDRMProtected) {
		return fail(err)
	}
	if pb == nil {
		return fail(sdk.ErrAnonymousLimited)
	}
	<-a.playSlot
	slotHeld = false
	r.Protected = pb.Protected
	for _, s := range pb.Streams {
		u, _ := url.Parse(s.URL)
		host := ""
		if u != nil {
			host = u.Hostname()
		}
		g.Streams = append(g.Streams, streamDiagnostic{Definition: s.Definition, Codec: s.Codec, Protected: s.Protected, Host: host})
	}
	g.Stage = "playback_model"
	r.State = "model_received"
	g.Stage = "media_preparation"
	ctx = context.WithValue(ctx, mediaIdentityKey{}, mediaIdentity{seriesID, number})
	media, err := a.prepareMedia(ctx, pb)
	if err != nil {
		g.ErrorCode = "media_preparation_failed"
		g.Message = err.Error()
		r.Notes = append(r.Notes, g.Message)
		return r, nil
	}
	r.MediaURL = media
	r.DurationSeconds = pb.DurationSeconds
	if strings.HasSuffix(media, ".m3u8") {
		r.MediaType = "hls"
		r.DurationSeconds = pb.DurationSeconds
	}
	r.Quality, r.Qualities, r.Fallback = playbackChoices(pb, requestedQuality(ctx))
	r.MediaSource = "官方游客接口 → 官方 CDN → 本机 FFmpeg → " + r.MediaType
	r.State = "media_ready"
	reportPreparation(ctx, "ready")
	g.Stage = "media_ready"
	r.Notes = append(r.Notes, "官方 CDN 视频已在本机转为 H.264/AAC MP4。尚需通过浏览器播放事件验证实际播放。", "缓存有容量及过期上限；媒体身份和密钥仅保留在本机。")
	a.mediaMu.Lock()
	defer a.mediaMu.Unlock()
	if a.guestResults == nil {
		a.guestResults = map[string]*inspection{}
	}
	a.guestResults[cacheKey] = playbackTicket(r)
	return r, nil
}

func validDeviceProfile(path string) bool {
	b, err := os.ReadFile(path)
	if err != nil {
		return false
	}
	var p sdk.DeviceProfile
	return json.Unmarshal(b, &p) == nil && numericID.MatchString(p.DeviceID) && numericID.MatchString(p.InstallID)
}

func (a *adapter) devicePath() string {
	if a.profilePath != "" {
		return a.profilePath
	}
	return filepath.Join(".cache", "anonymous.json")
}

// The same profile's recently fetched official directory already includes playable episode IDs.
func (a *adapter) playbackMetadata(ctx context.Context, client seriesBatchReader, id string) ([]model.SeriesDetail, error) {
	if b, ok := a.cachedCatalog("series:" + id); ok {
		var d dramaDetail
		if json.Unmarshal(b, &d) == nil && d.ID == id && len(d.Episodes) > 0 && len(d.Episodes) <= 5000 {
			out := model.SeriesDetail{Series: &model.Series{SeriesSummary: model.SeriesSummary{ID: d.ID, Title: d.Title, Description: d.Description, CoverURL: d.Cover, EpisodeCount: d.EpisodeCount}}}
			for _, e := range d.Episodes {
				out.Episodes = append(out.Episodes, model.Episode{ID: e.ID, Number: e.Number, Playable: e.State == "listed"})
			}
			return []model.SeriesDetail{out}, nil
		}
	}
	return client.GetSeriesBatch(ctx, []string{id})
}
