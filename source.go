package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"
)

const officialOrigin = "https://hongguoduanju.com"
const maxPageBytes = 4 << 20

var numericID = regexp.MustCompile(`^[0-9]{10,24}$`)
var pagePath = regexp.MustCompile(`^/player/([0-9]{10,24})(?:/([A-Za-z0-9_-]{1,160}))?/?$`)
var routerAssignment = regexp.MustCompile(`\b_ROUTER_DATA\s*=\s*\{`)

type episode struct {
	Number  int    `json:"number"`
	ID      string `json:"id,omitempty"`
	PageURL string `json:"pageUrl,omitempty"`
	State   string `json:"state"`
}
type mediaProbe struct {
	Status       int    `json:"httpStatus"`
	ContentType  string `json:"contentType"`
	ContentRange string `json:"contentRange,omitempty"`
	MP4Header    bool   `json:"mp4Header"`
	Error        string `json:"error,omitempty"`
}
type inspection struct {
	OutputCodec        string           `json:"outputCodec,omitempty"`
	StartupSafe        *bool            `json:"startupSafe,omitempty"`
	ProductionComplete bool             `json:"productionComplete,omitempty"`
	ProducedSeconds    float64          `json:"producedSeconds,omitempty"`
	Channel            string           `json:"channel"`
	Guest              *guestDiagnostic `json:"guest,omitempty"`
	SourceURL          string           `json:"sourceUrl"`
	CheckedAt          string           `json:"checkedAt"`
	Title              string           `json:"title"`
	Intro              string           `json:"intro"`
	Cover              string           `json:"cover,omitempty"`
	SeriesID           string           `json:"seriesId"`
	CurrentID          string           `json:"currentId"`
	CurrentEpisode     int              `json:"currentEpisode"`
	Total              int              `json:"total"`
	Accessible         int              `json:"accessible"`
	Protected          bool             `json:"protectedPlayback"`
	LoginRequired      bool             `json:"loginRequired"`
	Episodes           []episode        `json:"episodes"`
	MediaType          string           `json:"mediaType,omitempty"`
	DurationSeconds    int              `json:"durationSeconds,omitempty"`
	MediaURL           string           `json:"mediaUrl,omitempty"`
	MediaSource        string           `json:"mediaSource,omitempty"`
	Probe              *mediaProbe      `json:"probe,omitempty"`
	Quality            string           `json:"quality,omitempty"`
	Qualities          []string         `json:"qualities,omitempty"`
	Fallback           bool             `json:"qualityFallback,omitempty"`
	CacheHit           bool             `json:"cacheHit,omitempty"`
	PreparationMS      int64            `json:"preparationMs,omitempty"`
	State              string           `json:"state"`
	Notes              []string         `json:"notes"`
}
type pageData struct {
	Protected bool   `json:"protectedPlayback"`
	Success   *bool  `json:"isSuccess"`
	SeriesID  string `json:"series_id"`
	Vid       string `json:"vid"`
	Request   struct {
		LoginRequired bool `json:"pcLoginRequired"`
	} `json:"req"`
	PublicSEO struct {
		Available bool   `json:"available"`
		SeriesID  string `json:"seriesId"`
		ItemID    string `json:"itemId"`
	} `json:"publicVideoSeo"`
	Detail struct {
		ID         string   `json:"series_id"`
		Title      string   `json:"series_name"`
		Intro      string   `json:"series_intro"`
		Cover      string   `json:"series_cover"`
		Count      int      `json:"episode_cnt"`
		Accessible int      `json:"accessible_episode_cnt"`
		Videos     []string `json:"vid_list"`
	} `json:"seriesDetail"`
}

type adapter struct {
	handlerOnce     sync.Once
	handler         http.Handler
	prepare         func(context.Context, string, int) (*inspection, error)
	profileID       string
	profilePath     string
	profilesOnce    sync.Once
	profiles        *profileRegistry
	coordinatorOnce sync.Once
	coordinator     *mediaCoordinator
	cursorMu        sync.Mutex
	feedCursors     map[string]feedCursor

	client       *http.Client
	playOnce     sync.Once
	playSlot     chan struct{}
	mediaMu      sync.Mutex
	mediaFiles   map[string]string
	mediaOrder   []string
	guestResults map[string]*inspection
	sdkPoolOnce  sync.Once
	sdkPool      *runtimePool
	catalogMu    sync.Mutex
	catalogCache map[string]catalogCacheEntry
}

func officialURL(u *url.URL) bool {
	return u.Scheme == "https" && u.Host == "hongguoduanju.com" && u.User == nil
}
func newAdapter() *adapter {
	return &adapter{client: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !officialURL(req.URL) {
			return errors.New("上游重定向超出官方域名或次数限制")
		}
		return nil
	}}}
}
func canonicalPage(input string) (string, error) {
	input = strings.TrimSpace(input)
	if numericID.MatchString(input) {
		return officialOrigin + "/player/" + input, nil
	}
	u, err := url.Parse(input)
	if len(input) > 512 || err != nil || !officialURL(u) || !pagePath.MatchString(u.Path) || u.RawPath != "" {
		return "", errors.New("请输入红果官方 https://hongguoduanju.com/player/剧集ID 链接，或数字剧集 ID")
	}
	return officialOrigin + strings.TrimSuffix(u.Path, "/"), nil
}
func (a *adapter) get(page string) ([]byte, error) {
	req, _ := http.NewRequest(http.MethodGet, page, nil)
	req.Header.Set("Accept", "text/html")
	req.Header.Set("User-Agent", "HongguoLocalVerifier/0.1")
	res, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("无法连接官方页面：%w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("官方页面返回 HTTP %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, maxPageBytes+1))
	if err != nil {
		return nil, fmt.Errorf("读取官方页面失败：%w", err)
	}
	if len(b) > maxPageBytes {
		return nil, errors.New("官方页面超过 4 MiB 限制")
	}
	return b, nil
}
func (a *adapter) inspect(input string) (*inspection, error) {
	page, err := canonicalPage(input)
	if err != nil {
		return nil, err
	}
	body, err := a.get(page)
	if err != nil {
		return nil, err
	}
	result, err := parsePage(body, page)
	if err != nil {
		return nil, err
	}
	if result.MediaURL != "" {
		result.Probe = a.probe(result.MediaURL)
	}
	return result, nil
}
func parsePage(body []byte, page string) (*inspection, error) {
	// Decode the actual JSON assignment, never evaluate remote JavaScript.
	m := routerAssignment.FindIndex(body)
	if m == nil {
		return nil, errors.New("官方页面没有可识别的剧集数据；可能是访问校验或页面结构变化")
	}
	var root struct {
		Loader map[string]json.RawMessage `json:"loaderData"`
	}
	if err := json.NewDecoder(bytes.NewReader(body[m[1]-1:])).Decode(&root); err != nil {
		return nil, errors.New("官方剧集数据解析失败")
	}
	var p pageData
	found := false
	for _, key := range []string{"player_(series_id)/page", "player_(series_id)/(vid)/page"} {
		if raw, ok := root.Loader[key]; ok {
			if json.Unmarshal(raw, &p) != nil {
				return nil, errors.New("官方剧集数据格式不兼容")
			}
			found = true
			break
		}
	}
	if !found || p.Detail.ID == "" || p.Detail.Title == "" {
		return nil, errors.New("官方未返回该剧集信息，请检查链接")
	}
	if p.Success != nil && !*p.Success {
		return nil, errors.New("官方返回剧集请求失败")
	}
	if p.Detail.Count < 0 || p.Detail.Count > 5000 || p.Detail.Accessible < 0 || len(p.Detail.Videos) > 5000 {
		return nil, errors.New("官方分集数量超出验证范围")
	}
	result := &inspection{Channel: "web", SourceURL: page, CheckedAt: time.Now().UTC().Format(time.RFC3339), Title: p.Detail.Title, Intro: p.Detail.Intro, Cover: p.Detail.Cover, SeriesID: p.Detail.ID, CurrentID: p.Vid, Total: p.Detail.Count, Accessible: p.Detail.Accessible, Protected: p.Protected, LoginRequired: p.Request.LoginRequired, Episodes: []episode{}, Notes: []string{}, State: "no_media"}
	for i := 1; i <= p.Detail.Count; i++ {
		e := episode{Number: i, State: "not_provided"}
		if i <= len(p.Detail.Videos) {
			e.ID = p.Detail.Videos[i-1]
			if regexp.MustCompile(`^[A-Za-z0-9_-]{1,160}$`).MatchString(e.ID) {
				e.PageURL = officialOrigin + "/player/" + p.Detail.ID + "/" + e.ID
				e.State = "listed"
			} else {
				e.ID = ""
			}
			if e.ID == p.Vid {
				result.CurrentEpisode = i
			}
		}
		result.Episodes = append(result.Episodes, e)
	}
	// Only accept a video src literally published in HTML, never manufacture an address from a locked ID.
	if src := videoSource(body); src != "" {
		base, _ := url.Parse(officialOrigin)
		u, err := url.Parse(src)
		if err == nil {
			u = base.ResolveReference(u)
			if officialURL(u) && strings.HasPrefix(u.Path, "/video/public/") && strings.HasSuffix(u.Path, ".mp4") {
				result.MediaURL = u.String()
				result.MediaSource = "官方 HTML <video src>"
				result.State = "candidate"
			}
		}
	}
	result.Notes = append(result.Notes, fmt.Sprintf("官方 accessible_episode_cnt=%d；vid_list 提供 %d 个 ID；整剧 %d 集。", p.Detail.Accessible, len(p.Detail.Videos), p.Detail.Count))
	if p.Protected {
		result.Notes = append(result.Notes, "官方 protectedPlayback=true；公开 HTML 地址不代表获得 App 的完整播放权限。")
	}
	if p.Request.LoginRequired {
		result.Notes = append(result.Notes, "官方返回 pcLoginRequired=true；本工具未接入账号登录。")
	}
	if result.MediaURL != "" {
		result.Notes = append(result.Notes, "这是官方公开页面提供的候选视频。需要检查实际内容；SEO、预览或占位视频不能视为正片。")
	} else {
		result.Notes = append(result.Notes, "官方 HTML 未提供支持的公开 MP4 视频源。")
	}
	return result, nil
}

var videoTag = regexp.MustCompile(`(?is)<video\b[^>]*>`)
var srcAttr = regexp.MustCompile(`(?i)\bsrc\s*=\s*(?:"([^"]+)"|'([^']+)')`)

func videoSource(body []byte) string {
	for _, tag := range videoTag.FindAll(body, -1) {
		m := srcAttr.FindSubmatch(tag)
		if len(m) > 0 {
			if len(m[1]) > 0 {
				return html.UnescapeString(string(m[1]))
			}
			return html.UnescapeString(string(m[2]))
		}
	}
	return ""
}
func (a *adapter) probe(media string) *mediaProbe {
	p := &mediaProbe{}
	req, _ := http.NewRequest(http.MethodGet, media, nil)
	req.Header.Set("Range", "bytes=0-1023")
	req.Header.Set("User-Agent", "HongguoLocalVerifier/0.1")
	res, err := a.client.Do(req)
	if err != nil {
		p.Error = "媒体请求失败：" + err.Error()
		return p
	}
	defer res.Body.Close()
	p.Status = res.StatusCode
	p.ContentType = res.Header.Get("Content-Type")
	p.ContentRange = res.Header.Get("Content-Range")
	b, err := io.ReadAll(io.LimitReader(res.Body, 1024))
	if err != nil {
		p.Error = "读取媒体样本失败：" + err.Error()
		return p
	}
	p.MP4Header = len(b) >= 12 && string(b[4:8]) == "ftyp"
	if p.Status != 200 && p.Status != 206 {
		p.Error = fmt.Sprintf("媒体返回 HTTP %d", p.Status)
	} else if !p.MP4Header {
		p.Error = "响应开头没有 MP4 ftyp 文件头"
	}
	return p
}
