package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type deployment struct {
	origins map[string]bool
	hosts   map[string]bool
	primary string
	secure  bool
}

func deploymentConfig(port int) (deployment, error) {
	d := deployment{origins: map[string]bool{}, hosts: map[string]bool{}}
	raw := os.Getenv("HONGGUO_PUBLIC_URL")
	if raw == "" {
		for _, host := range []string{"127.0.0.1", "localhost"} {
			origin := "http://" + net.JoinHostPort(host, strconv.Itoa(port))
			d.origins[origin] = true
			d.hosts[strings.TrimPrefix(origin, "http://")] = true
			if d.primary == "" {
				d.primary = origin
			}
		}
		return d, nil
	}
	u, err := url.Parse(raw)
	if err != nil || u == nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" {
		return d, errors.New("HONGGUO_PUBLIC_URL 必须是完整 HTTP(S) 来源，例如 https://hg.example.com，不含路径、账号、参数或片段")
	}
	if p := u.Port(); p != "" {
		n, e := strconv.Atoi(p)
		if e != nil || n < 1 || n > 65535 {
			return d, errors.New("HONGGUO_PUBLIC_URL 端口无效")
		}
	}
	host := strings.ToLower(u.Host)
	if u.Scheme == "https" && u.Port() == "443" || u.Scheme == "http" && u.Port() == "80" {
		host = strings.ToLower(u.Hostname())
		if strings.Contains(host, ":") {
			host = "[" + host + "]"
		}
	}
	d.primary = u.Scheme + "://" + host
	d.origins[d.primary] = true
	d.hosts[host] = true
	d.secure = u.Scheme == "https"
	return d, nil
}
func (d deployment) allows(r *http.Request) bool {
	if !d.hosts[strings.ToLower(r.Host)] {
		return false
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		if !d.origins[origin] {
			return false
		}
		u, err := url.Parse(origin)
		if err != nil || !strings.EqualFold(u.Host, r.Host) {
			return false
		}
	}
	return r.Header.Get("Sec-Fetch-Site") != "cross-site"
}
func healthCheck(port int, d deployment) error {
	req, _ := http.NewRequest("GET", fmt.Sprintf("http://127.0.0.1:%d/api/health", port), nil)
	u, _ := url.Parse(d.primary)
	req.Host = u.Host
	client := http.Client{Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(req)
	if err != nil {
		return errors.New("服务健康检查连接失败")
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("服务健康检查失败：HTTP %d", res.StatusCode)
	}
	return nil
}
