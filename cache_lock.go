package main

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// A media directory belongs to one process. This makes orphan cleanup and the disk budget safe across restarts.
func lockMediaCache() (*os.File, error) {
	dir := filepath.Join(".cache", "media")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		return nil, errors.New("当前项目已有媒体服务运行，请使用它的网页诊断，或先停止该服务")
	}
	return f, nil
}
