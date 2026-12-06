package main

import "math"

func startupReady(available, elapsed float64, duration int, complete bool) bool {
	if complete {
		return true
	}
	target := math.Min(12, math.Max(2, float64(duration)/4))
	if elapsed > 0 && available/elapsed < 1.25 {
		target = math.Min(20, math.Max(2, float64(duration)/3))
	}
	return available >= target
}

// Keep the source resolution; constrain encoder peaks instead of downscaling.
func transcodeOptions() []string {
	return []string{"-threads", "1", "-c:v", "libx264", "-preset", "ultrafast", "-crf", "25", "-maxrate", "3000k", "-bufsize", "6000k", "-pix_fmt", "yuv420p", "-force_key_frames", "expr:gte(t,n_forced*2)", "-c:a", "aac", "-b:a", "128k"}
}
