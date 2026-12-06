package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"testing"
)

func TestDeploymentRejectsMalformedPublicOrigins(t *testing.T) {
	for _, raw := range []string{"example.com", "ftp://example.com", "https://u:p@example.com", "https://example.com/app", "https://example.com?token=x", "https://example.com#fragment", "https://example.com:99999"} {
		t.Setenv("HONGGUO_PUBLIC_URL", raw)
		if _, err := deploymentConfig(17890); err == nil {
			t.Fatal("invalid origin accepted", raw)
		}
	}
}
func TestDeploymentDefaultAndProxyBoundaries(t *testing.T) {
	for _, public := range []string{"", "https://hg.example.com", "http://localhost:18888", "https://hg.example.com:443/"} {
		t.Setenv("HONGGUO_PUBLIC_URL", public)
		d, err := deploymentConfig(17890)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := url.Parse(d.primary)
		good := httptest.NewRequest("GET", d.primary+"/api/health", nil)
		good.Header.Set("Origin", d.primary)
		if !d.allows(good) {
			t.Fatal("valid origin rejected", d.primary)
		}
		for _, c := range []struct{ host, origin, site string }{{"evil.test", d.primary, ""}, {u.Host, "https://evil.test", ""}, {u.Host, d.primary, "cross-site"}, {"127.0.0.1:17890", "https://evil.test", ""}} {
			r := httptest.NewRequest("GET", "http://"+c.host+"/api/health", nil)
			r.Header.Set("Origin", c.origin)
			r.Header.Set("Sec-Fetch-Site", c.site)
			if d.allows(r) {
				t.Fatal("untrusted request accepted", c)
			}
		}
	}
}
func TestHTTPSProfileCookieAndHealthDoNotLeakProfiles(t *testing.T) {
	t.Setenv("HONGGUO_PUBLIC_URL", "https://hg.example.com")
	a := newAdapter()
	a.profiles = &profileRegistry{entries: map[string]*browserProfile{}, dir: t.TempDir()}
	a.profilesOnce.Do(func() {})
	h := newHandler(a, 17890)
	r := httptest.NewRequest("GET", "https://hg.example.com/api/health", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 || len(a.profiles.entries) != 0 {
		t.Fatal("health created profile", w.Code)
	}
	r = httptest.NewRequest("GET", "https://hg.example.com/api/profile", nil)
	r.Header.Set("Origin", "https://evil.test")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 || len(a.profiles.entries) != 0 {
		t.Fatal("rejected request created profile")
	}
	r = httptest.NewRequest("GET", "http://hg.example.com/api/profile", nil)
	r.Header.Set("Origin", "https://hg.example.com")
	w = httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("HTTPS proxy cookie flags missing")
	}
}
func TestHealthProbeUsesConfiguredPublicHost(t *testing.T) {
	t.Setenv("HONGGUO_PUBLIC_URL", "https://hg.example.com")
	a := newAdapter()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "hg.example.com" || r.URL.Path != "/api/health" {
			t.Error("invalid health probe")
		}
		newHandler(a, 17890).ServeHTTP(w, r)
	}))
	defer server.Close()
	u, _ := url.Parse(server.URL)
	port, _ := strconv.Atoi(u.Port())
	d, _ := deploymentConfig(port)
	if err := healthCheck(port, d); err != nil {
		t.Fatal(err)
	}
}
