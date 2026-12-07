package main

import (
	"runtime"
	"syscall"
)

// CPU values are cumulative seconds, not an invented instantaneous utilization.
// Container-wide CPU/RSS (including active FFmpeg) is measured by docker stats.
func processResources() map[string]any {
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	cpu := func(who int) float64 {
		var r syscall.Rusage
		if syscall.Getrusage(who, &r) != nil {
			return 0
		}
		return float64(r.Utime.Sec+r.Stime.Sec) + float64(r.Utime.Usec+r.Stime.Usec)/1e6
	}
	return map[string]any{"goHeapBytes": memory.HeapAlloc, "goroutines": runtime.NumGoroutine(), "processCPUSeconds": cpu(syscall.RUSAGE_SELF), "completedChildrenCPUSeconds": cpu(syscall.RUSAGE_CHILDREN)}
}
