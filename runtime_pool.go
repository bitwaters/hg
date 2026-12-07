package main

import (
	"context"
	"errors"
	"github.com/beilunyang/openhongguo/adapters"
	"github.com/beilunyang/openhongguo/adapters/httptransport"
	"github.com/beilunyang/openhongguo/sdk"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"
)

// Adapters are stable authorization owners; only their expensive runtime is leased.
type sdkRuntime struct {
	client *sdk.Client
	users  int
	used   time.Time
}
type runtimePool struct {
	sync.Mutex
	entries map[*adapter]*sdkRuntime
}

func envCapacity(name string, fallback, ceiling int) int {
	v, e := strconv.Atoi(os.Getenv(name))
	if e != nil || v < 1 || v > ceiling {
		return fallback
	}
	return v
}
func profileCapacity() int { return envCapacity("HONGGUO_PROFILE_LIMIT", 256, 4096) }
func runtimeCapacity() int { return envCapacity("HONGGUO_RUNTIME_LIMIT", 32, 256) }
func sessionCapacity() int { return envCapacity("HONGGUO_SESSION_LIMIT", 64, 512) }
func waitingCapacity() int { return envCapacity("HONGGUO_WAITING_ASSETS", 8, 64) }
func (p *runtimePool) reclaimLocked(now time.Time, force bool) bool {
	var oldest *adapter
	for a, r := range p.entries {
		if r.users == 0 && (force || now.Sub(r.used) >= 10*time.Minute) && (oldest == nil || r.used.Before(p.entries[oldest].used)) {
			oldest = a
		}
	}
	if oldest == nil {
		return false
	}
	delete(p.entries, oldest)
	oldest.catalogMu.Lock()
	oldest.catalogCache = nil
	oldest.catalogMu.Unlock()
	return true
}
func (a *adapter) acquireGuest(ctx context.Context) (*sdk.Client, func(), error) {
	a.sdkPoolOnce.Do(func() {
		if a.sdkPool == nil {
			a.sdkPool = &runtimePool{entries: map[*adapter]*sdkRuntime{}}
		}
	})
	p := a.sdkPool
	p.Lock()
	defer p.Unlock()
	now := time.Now()
	for p.reclaimLocked(now, false) {
	}
	r := p.entries[a]
	if r == nil {
		for len(p.entries) >= runtimeCapacity() {
			if !p.reclaimLocked(now, true) {
				return nil, func() {}, &capacityError{"runtime_full", "官方接口正忙，请稍后重试"}
			}
		}
		if err := ctx.Err(); err != nil {
			return nil, func() {}, err
		}
		path := a.devicePath()
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			return nil, func() {}, errors.New("无法创建本地设备目录")
		}
		client, err := adapters.NewClient(path, sdk.Options{RetryAttempts: 1, DeviceResets: sdk.Int(0), Transport: tracingTransport{base: httptransport.New()}})
		if err != nil {
			return nil, func() {}, err
		}
		r = &sdkRuntime{client: client}
		p.entries[a] = r
	}
	r.users++
	r.used = now
	var once sync.Once
	release := func() { once.Do(func() { p.Lock(); r.users--; r.used = time.Now(); p.Unlock() }) }
	return r.client, release, nil
}

type capacityError struct{ Code, Message string }

func (e *capacityError) Error() string { return e.Message }
func capacityFailure(err error) bool {
	var e *capacityError
	return errors.As(err, &e) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
