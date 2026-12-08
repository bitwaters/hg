package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const inputBlockSize int64 = 512 << 10

// This proxy is reachable only on loopback with an unguessable path. FFmpeg never receives the signed CDN URL.
type rangeInput struct {
	ctx                    context.Context
	client                 *http.Client
	source, dir, validator string
	lastModified           string
	size                   int64
	mu                     sync.Mutex
	network                chan struct{}
	downloaded             int64
	observe                func(int64, bool)
}

func officialMediaClient() *http.Client {
	return &http.Client{Timeout: 50 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) >= 3 || !allowedCDN(r.URL) {
			return errors.New("媒体重定向被拒绝")
		}
		return nil
	}}
}
func newRangeInput(ctx context.Context, source, dir string, slots chan struct{}) (*rangeInput, error) {
	u, e := url.Parse(source)
	if e != nil || !allowedCDN(u) {
		return nil, errors.New("媒体来源不支持渐进读取")
	}
	select {
	case slots <- struct{}{}:
		defer func() { <-slots }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	client := officialMediaClient()
	req, _ := http.NewRequestWithContext(ctx, "HEAD", source, nil)
	res, e := client.Do(req)
	if e != nil {
		return nil, errors.New("无法读取媒体长度")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.ContentLength <= 0 || res.ContentLength > maxMediaBytes {
		return nil, errors.New("媒体长度不支持渐进读取")
	}
	validator := res.Header.Get("ETag")
	if validator == "" {
		validator = res.Header.Get("Last-Modified")
	}
	identity := fmt.Sprintf("%d/%s", res.ContentLength, validator)
	old, _ := os.ReadFile(filepath.Join(dir, "validator"))
	if validator == "" || string(old) != identity {
		_ = os.RemoveAll(dir)
	}
	if e = os.MkdirAll(dir, 0700); e != nil {
		return nil, e
	}
	if e = os.WriteFile(filepath.Join(dir, "validator"), []byte(identity), 0600); e != nil {
		return nil, e
	}
	return &rangeInput{ctx: ctx, client: client, source: source, dir: dir, size: res.ContentLength, validator: res.Header.Get("ETag"), lastModified: res.Header.Get("Last-Modified"), network: slots}, nil
}
func (p *rangeInput) block(index int64) ([]byte, error) {
	return p.blockContext(p.ctx, index)
}
func (p *rangeInput) blockContext(reqCtx context.Context, index int64) ([]byte, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	start := index * inputBlockSize
	end := min(start+inputBlockSize, p.size) - 1
	if start < 0 || start >= p.size {
		return nil, io.EOF
	}
	path := filepath.Join(p.dir, fmt.Sprintf("%06d.chunk", index))
	if f, e := os.Open(filepath.Join(p.dir, "whole.mp4")); e == nil {
		defer f.Close()
		b := make([]byte, end-start+1)
		if _, e = f.ReadAt(b, start); e == nil {
			if p.observe != nil {
				p.observe(int64(len(b)), true)
			}
			return b, nil
		}
	}
	if b, e := os.ReadFile(path); e == nil && int64(len(b)) == end-start+1 {
		if p.observe != nil {
			p.observe(int64(len(b)), true)
		}
		return b, nil
	}
	workCtx, cancel := context.WithCancel(p.ctx)
	defer cancel()
	if reqCtx != nil && reqCtx != p.ctx {
		stop := context.AfterFunc(reqCtx, cancel)
		defer stop()
	}
	select {
	case p.network <- struct{}{}:
		defer func() { <-p.network }()
	case <-workCtx.Done():
		return nil, workCtx.Err()
	}
	req, _ := http.NewRequestWithContext(workCtx, "GET", p.source, nil)
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, end))
	if p.validator != "" {
		req.Header.Set("If-Match", p.validator)
	} else if p.lastModified != "" {
		req.Header.Set("If-Unmodified-Since", p.lastModified)
	}
	res, e := p.client.Do(req)
	if e != nil {
		return nil, errors.New("分块下载失败")
	}
	defer res.Body.Close()
	if res.StatusCode == 200 && res.ContentLength == p.size {
		temp := filepath.Join(p.dir, "whole.mp4.part")
		f, err := os.OpenFile(temp, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
		if err != nil {
			return nil, err
		}
		n, err := io.Copy(f, io.LimitReader(res.Body, p.size+1))
		closeErr := f.Close()
		if err != nil || closeErr != nil || n != p.size {
			_ = os.Remove(temp)
			return nil, errors.New("完整源文件下载失败")
		}
		if err = os.Rename(temp, filepath.Join(p.dir, "whole.mp4")); err != nil {
			return nil, err
		}
		if p.observe != nil {
			p.observe(n, false)
		}
		f, err = os.Open(filepath.Join(p.dir, "whole.mp4"))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		b := make([]byte, end-start+1)
		_, err = f.ReadAt(b, start)
		return b, err
	}
	if res.StatusCode != 206 || res.Header.Get("Content-Range") != fmt.Sprintf("bytes %d-%d/%d", start, end, p.size) {
		return nil, errors.New("CDN不支持已验证的Range读取")
	}
	b, e := io.ReadAll(io.LimitReader(res.Body, end-start+2))
	if e != nil || int64(len(b)) != end-start+1 {
		return nil, errors.New("媒体输入块不完整")
	}
	if e = os.WriteFile(path+".part", b, 0600); e != nil {
		return nil, e
	}
	if e = os.Rename(path+".part", path); e != nil {
		return nil, e
	}
	p.downloaded += int64(len(b))
	if p.observe != nil {
		p.observe(int64(len(b)), false)
	}
	return b, nil
}
type rangeProxyServer struct {
	URL string
	srv *http.Server
	ln  net.Listener
}

func (s *rangeProxyServer) Close() {
	if s == nil {
		return
	}
	if s.srv != nil {
		_ = s.srv.Close()
	}
	if s.ln != nil {
		_ = s.ln.Close()
	}
}

func (p *rangeInput) server() *rangeProxyServer {
	token := "/" + randomToken()
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != token || (r.Method != "GET" && r.Method != "HEAD") {
			http.NotFound(w, r)
			return
		}
		start, end := int64(0), p.size-1
		status := 200
		if raw := r.Header.Get("Range"); raw != "" {
			parts := strings.Split(strings.TrimPrefix(raw, "bytes="), "-")
			if !strings.HasPrefix(raw, "bytes=") || len(parts) != 2 {
				w.WriteHeader(416)
				return
			}
			var e error
			start, e = strconv.ParseInt(parts[0], 10, 64)
			if e != nil {
				w.WriteHeader(416)
				return
			}
			if parts[1] != "" {
				end, e = strconv.ParseInt(parts[1], 10, 64)
				if e != nil {
					w.WriteHeader(416)
					return
				}
			}
			end = min(end, p.size-1)
			if start < 0 || start > end {
				w.WriteHeader(416)
				return
			}
			status = 206
			w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, p.size))
		}
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Type", "video/mp4")
		w.Header().Set("Content-Length", strconv.FormatInt(end-start+1, 10))
		w.WriteHeader(status)
		if r.Method == "HEAD" {
			return
		}
		for pos := start; pos <= end; {
			if r.Context().Err() != nil {
				return
			}
			b, e := p.blockContext(r.Context(), pos/inputBlockSize)
			if e != nil {
				return
			}
			offset := pos % inputBlockSize
			n := min(int64(len(b))-offset, end-pos+1)
			if _, e = w.Write(b[offset : offset+n]); e != nil {
				return
			}
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			pos += n
		}
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		panic(err)
	}
	srv := &http.Server{Handler: handler, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return &rangeProxyServer{URL: "http://" + ln.Addr().String() + token, srv: srv, ln: ln}
}
