package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"
)

const profileCookie = "hongguo_profile"

var profilePattern = regexp.MustCompile(`^[a-f0-9]{40}$`)

type browserProfile struct {
	ID      string    `json:"id"`
	Used    time.Time `json:"used"`
	Adapter *adapter  `json:"-"`
	Active  int       `json:"-"`
	Saved   time.Time `json:"-"`
}
type profileRegistry struct {
	sync.Mutex
	entries map[string]*browserProfile
	dir     string
}

func randomToken() string {
	b := make([]byte, 20)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}
func (a *adapter) profileRequest(w http.ResponseWriter, r *http.Request, port int) {
	config, _ := deploymentConfig(port)
	a.profileRequestWithConfig(w, r, port, config)
}

func (a *adapter) profileRequestWithConfig(w http.ResponseWriter, r *http.Request, port int, config deployment) {
	a.profilesOnce.Do(func() {
		dir := filepath.Join(".cache", "profiles")
		_ = os.MkdirAll(dir, 0700)
		a.profiles = &profileRegistry{entries: map[string]*browserProfile{}, dir: dir}
		files, _ := os.ReadDir(dir)
		for _, f := range files {
			if !f.IsDir() || !profilePattern.MatchString(f.Name()) {
				continue
			}
			var p browserProfile
			b, e := os.ReadFile(filepath.Join(dir, f.Name(), "profile.json"))
			if e == nil && json.Unmarshal(b, &p) == nil && p.ID == f.Name() && time.Since(p.Used) < 30*24*time.Hour {
				a.profiles.entries[p.ID] = &p
			} else {
				_ = os.RemoveAll(filepath.Join(dir, f.Name()))
			}
		}
	})
	reg := a.profiles
	reg.Lock()
	now := time.Now()
	for id, p := range reg.entries {
		if p.Active == 0 && now.Sub(p.Used) > 30*24*time.Hour {
			delete(reg.entries, id)
			_ = os.RemoveAll(filepath.Join(reg.dir, id))
		}
	}
	id := ""
	if c, e := r.Cookie(profileCookie); e == nil && profilePattern.MatchString(c.Value) {
		id = c.Value
	}
	p := reg.entries[id]
	reset := r.URL.Path == "/api/profile" && r.Method == http.MethodDelete
	if reset {
		if p != nil {
			p.Used = now.Add(-31 * 24 * time.Hour)
		}
		if p != nil && p.Active == 0 {
			delete(reg.entries, id)
			_ = os.RemoveAll(filepath.Join(reg.dir, id))
		}
		p = nil
	}
	if p == nil {
		if len(reg.entries) >= profileCapacity() {
			reg.Unlock()
			writeJSON(w, 429, map[string]string{"code": "profile_full", "error": fmt.Sprintf("浏览器档案已达%d个上限，请先清理闲置档案。", profileCapacity())})
			return
		}
		id = randomToken()
		p = &browserProfile{ID: id, Used: now}
		reg.entries[id] = p
	}
	p.Used = now
	dir := filepath.Join(reg.dir, id)
	var err error
	if p.Saved.IsZero() || now.Sub(p.Saved) >= time.Minute {
		err = os.MkdirAll(dir, 0700)
		b, _ := json.Marshal(p)
		if err == nil {
			err = saveProfile(filepath.Join(dir, "profile.json"), b)
		}
		if err == nil {
			p.Saved = now
		}
	}
	if err != nil {
		reg.Unlock()
		writeJSON(w, 500, map[string]string{"error": "无法保存浏览器档案"})
		return
	}
	if p.Adapter == nil {
		p.Adapter = newAdapter()
		a.sdkPoolOnce.Do(func() { a.sdkPool = &runtimePool{entries: map[*adapter]*sdkRuntime{}} })
		p.Adapter.sdkPool = a.sdkPool
		p.Adapter.profileID = id
		p.Adapter.profilePath = filepath.Join(dir, "device.json")
		p.Adapter.coordinator = a.mediaCoordinator()
		p.Adapter.bindPackages()
	}
	child := p.Adapter
	p.Active++
	reg.Unlock()
	defer func() { reg.Lock(); p.Active--; reg.Unlock() }()
	http.SetCookie(w, &http.Cookie{Secure: config.secure || r.TLS != nil, Name: profileCookie, Value: id, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, MaxAge: 30 * 24 * 60 * 60})
	if r.URL.Path == "/api/profile" {
		if r.Method != http.MethodGet && r.Method != http.MethodDelete {
			writeJSON(w, 405, map[string]string{"error": "只支持 GET/DELETE"})
			return
		}
		writeJSON(w, 200, map[string]any{"independent": true, "recommendationSource": "官方客户端游客推荐", "feedbackSupported": false})
		return
	}
	child.handlerOnce.Do(func() { child.handler = newHandlerWithDeployment(child, port, config, nil) })
	child.handler.ServeHTTP(w, r)
}

func saveProfile(path string, data []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), "profile-*.tmp")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(data); e != nil {
		f.Close()
		return e
	}
	if e = f.Close(); e != nil {
		return e
	}
	return os.Rename(f.Name(), path)
}
