#!/bin/sh
# Synthetic media only. Run before test:browser; requires FFmpeg with libx265.
set -eu
repo_dir=$(CDPATH= cd -- "$(dirname -- "$0")/../.." && pwd)
ffmpeg_bin=${FFMPEG:-$repo_dir/.cache/tools/ffmpeg}
mkdir -p /tmp/hongguo-hls-fixture /tmp/hongguo-hevc-fixture /tmp/hongguo-hevc-tail-fixture
"$ffmpeg_bin" -hide_banner -loglevel error -y -f lavfi -i testsrc2=size=360x640:rate=24 -f lavfi -i sine=sample_rate=44100 -t 24 -c:v libx264 -threads 1 -pix_fmt yuv420p -g 48 -c:a aac /tmp/hongguo-ui-test.mp4
"$ffmpeg_bin" -hide_banner -loglevel error -y -i /tmp/hongguo-ui-test.mp4 -c copy -f hls -hls_time 2 -hls_playlist_type vod -hls_segment_type fmp4 -hls_fmp4_init_filename init.mp4 -hls_segment_filename /tmp/hongguo-hls-fixture/seg%06d.m4s /tmp/hongguo-hls-fixture/index.m3u8
"$ffmpeg_bin" -hide_banner -loglevel error -y -f lavfi -i testsrc2=size=360x640:rate=24 -t 24 -an -c:v libx265 -threads 1 -x265-params pools=1:frame-threads=1:log-level=error -pix_fmt yuv420p -tag:v hvc1 -g 48 -f hls -hls_time 2 -hls_playlist_type vod -hls_segment_type fmp4 -hls_fmp4_init_filename init.mp4 -hls_segment_filename /tmp/hongguo-hevc-fixture/seg%06d.m4s /tmp/hongguo-hevc-fixture/index.m3u8
"$ffmpeg_bin" -hide_banner -loglevel error -y -f lavfi -i testsrc2=size=360x640:rate=30 -f lavfi -i sine=frequency=440:sample_rate=44100:duration=25.45 -t 25.533333 -force_key_frames 25.466667 -c:v libx265 -threads 1 -x265-params pools=1:frame-threads=1:bframes=4:log-level=error -pix_fmt yuv420p -c:a aac -tag:v hvc1 -g 64 -f hls -hls_time 2 -hls_playlist_type vod -hls_segment_type fmp4 -hls_fmp4_init_filename init.mp4 -hls_segment_filename /tmp/hongguo-hevc-tail-fixture/seg%06d.m4s /tmp/hongguo-hevc-tail-fixture/index.m3u8
