package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type sourceEntry struct {
	gate chan struct{}
	refs int
	size int64
	used time.Time
	path string
}

func sourceID(asset string) string {
	sum := sha256.Sum256([]byte(strings.TrimSuffix(strings.TrimSuffix(baseAsset(asset), "/hevc-main-v1"), "/hevc-main-v2")))
	return hex.EncodeToString(sum[:20])
}

func (a *adapter) sharedInput(ctx context.Context, asset, legacy, source string) (*rangeInput, func(), error) {
	m := a.mediaCoordinator()
	id := sourceID(asset)
	m.Lock()
	if m.inputs == nil {
		m.inputs = map[string]*sourceEntry{}
	}
	e := m.inputs[id]
	if e == nil {
		e = &sourceEntry{gate: make(chan struct{}, 1), path: filepath.Join(m.dir, "_inputs", id)}
		m.inputs[id] = e
	}
	e.refs++
	e.used = time.Now()
	m.Unlock()
	releaseRef := func() { m.Lock(); e.refs--; e.used = time.Now(); m.Unlock() }
	select {
	case e.gate <- struct{}{}:
	case <-ctx.Done():
		releaseRef()
		return nil, nil, ctx.Err()
	}
	release := func() {
		size := packageSize(e.path)
		m.Lock()
		e.size = size
		m.Unlock()
		<-e.gate
		releaseRef()
	}
	// Preserve verified input from old packages without changing their tokens.
	if _, err := os.Stat(e.path); legacy != "" && os.IsNotExist(err) {
		_ = os.MkdirAll(filepath.Dir(e.path), 0700)
		_ = os.Rename(filepath.Join(legacy, "input"), e.path)
	}
	input, err := newRangeInput(ctx, source, e.path, m.network)
	if err != nil {
		release()
		return nil, nil, err
	}
	m.Lock()
	extra := max(int64(0), input.size-e.size)
	m.cleanInputsLocked(extra)
	var total int64
	for _, s := range m.inputs {
		total += s.size
	}
	room := total+extra <= m.limits().Input && m.usageLocked()+extra <= m.limits().Hard && m.freeLocked()-extra >= 3*GB
	if room {
		e.size = max(e.size, input.size)
	}
	m.Unlock()
	if !room {
		release()
		return nil, nil, errors.New("源文件缓存空间不足")
	}
	return input, release, nil
}

// Maintenance and admission reclaim idle source bytes. Queued and running users both
// hold references, so an output eviction cannot delete another producer's input.
func (m *mediaCoordinator) cleanInputsLocked(needs ...int64) {
	var need int64
	if len(needs) > 0 {
		need = needs[0]
	}
	list := []*sourceEntry{}
	var total int64
	for _, e := range m.inputs {
		total += e.size
		if e.refs == 0 {
			list = append(list, e)
		}
	}
	sort.Slice(list, func(i, j int) bool { return list[i].used.Before(list[j].used) })
	pressure := m.usageLocked()+need >= m.limits().High
	for _, e := range list {
		if e.refs != 0 {
			continue
		}
		if total+need <= m.limits().Input && time.Since(e.used) < 30*time.Minute && m.freeLocked() >= 4*GB && (!pressure || m.usageLocked()+need <= m.limits().Low) {
			continue
		}
		// Mark as referenced across filesystem work, closing admission/delete races.
		// Invariant: gate is released before refs drops to 0, so refs == 0 implies gate is free.
		e.refs++
		select {
		case e.gate <- struct{}{}:
		default:
			panic("source_store invariant violated: gate occupied while refs == 0")
		}
		m.Unlock()
		err := os.RemoveAll(e.path)
		m.Lock()
		e.refs--
		<-e.gate
		if err == nil {
			total -= e.size
			e.size = 0
			if e.refs == 0 {
				for id, current := range m.inputs {
					if current == e {
						delete(m.inputs, id)
						break
					}
				}
			}
		}
	}
}

func (m *mediaCoordinator) restoreInputs() {
	root := filepath.Join(m.dir, "_inputs")
	dirs, _ := os.ReadDir(root)
	if m.inputs == nil {
		m.inputs = map[string]*sourceEntry{}
	}
	for _, d := range dirs {
		if !d.IsDir() || !profilePattern.MatchString(d.Name()) {
			continue
		}
		path := filepath.Join(root, d.Name())
		info, err := d.Info()
		if err != nil {
			continue
		}
		m.inputs[d.Name()] = &sourceEntry{gate: make(chan struct{}, 1), path: path, size: packageSize(path), used: info.ModTime()}
	}
}

// MP4 is a derived artifact. Serialize concurrent requests without occupying
// a processing slot while waiting, and release idle lock metadata immediately.
func (m *mediaCoordinator) acquireConversion(ctx context.Context, key string) (func(), error) {
	m.Lock()
	if m.conversions == nil {
		m.conversions = map[string]*sourceEntry{}
	}
	e := m.conversions[key]
	if e == nil {
		if len(m.conversions) >= waitingCapacity()+2 {
			m.Unlock()
			return nil, &capacityError{"queue_full", "视频准备队列已满，请稍后重试"}
		}
		e = &sourceEntry{gate: make(chan struct{}, 1)}
		m.conversions[key] = e
	}
	e.refs++
	m.Unlock()
	drop := func() {
		m.Lock()
		e.refs--
		if e.refs == 0 {
			delete(m.conversions, key)
		}
		m.Unlock()
	}
	select {
	case e.gate <- struct{}{}:
	case <-ctx.Done():
		drop()
		return nil, ctx.Err()
	}
	return func() { <-e.gate; drop() }, nil
}
