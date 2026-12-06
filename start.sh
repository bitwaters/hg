#!/bin/sh
set -eu
cd "$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
export GOCACHE="$PWD/.cache/go-build"
export GOPATH="$PWD/.cache/go"
if ! command -v go >/dev/null 2>&1; then
  printf '%s\n' '请先安装 Go 1.22 或更高版本。'
  exit 1
fi
if [ ! -f web/app/index.html ]; then
  printf '%s\n' '前端尚未构建。请先运行：cd frontend && npm ci && npm run build'
  exit 1
fi
if ! command -v ffmpeg >/dev/null 2>&1 && [ ! -x .cache/tools/ffmpeg ] && [ -z "${FFMPEG:-}" ]; then
  printf '%s\n' '提示：尚未找到 FFmpeg。可先启动检查接口；实际播放需要安装 FFmpeg 或设置 FFMPEG。'
fi
exec go run . "$@"
