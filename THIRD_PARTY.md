# Third-party components

## Frontend dependencies

- ArtPlayer 5.4.0 — MIT, Copyright Harvey Zhao; source https://github.com/zhw2590582/ArtPlayer . Distribution notices are retained; full license in `web/app/THIRD_PARTY_LICENSES.txt`.
- React and React DOM 19.2.0 — MIT, Copyright Meta Platforms, Inc. and affiliates. Full licenses are shipped with the frontend notice.
- Vite 7.2.2 — MIT, build dependency; TypeScript 5.9.3 — Apache-2.0, development dependency.
- Playwright test 1.56.1 — Apache-2.0, development test dependency only.
- Exact versions are pinned in `frontend/package-lock.json`. Fakeflix is only a design reference; no code, Netflix logo, audio or movie assets were copied from it.

## openhongguo

- Version: v0.4.1 (pinned Go module, verified by go.sum)
- Source: https://github.com/beilunyang/openhongguo/tree/v0.4.1
- Copyright 2026 beilunyang
- License: Apache License 2.0 — https://github.com/beilunyang/openhongguo/blob/v0.4.1/LICENSE
- Consumed as a Go dependency, not copied into this repository. Source, license and notices remain in the Go module cache. Preserve upstream notices if distributing binaries.

## FFmpeg

- Project: https://ffmpeg.org/
- Optional executable provided by the user's environment, `FFMPEG`, or `.cache/tools/ffmpeg`.
- For this machine's local verification only, obtained the darwin-arm64 asset from https://github.com/eugeneware/ffmpeg-static/releases/tag/b6.1.1 . The executable itself reports FFmpeg **6.0**; release asset versions differ by platform.
- Download source and build documentation: https://github.com/eugeneware/ffmpeg-static
- Cached binary, build documentation and license are ignored and are not part of the tracked project. The selected build reports GPL and nonfree components; do not distribute that cached executable as part of this project. For distribution, choose a suitable build and follow its component licenses.

- hls.js 1.7.4（Apache-2.0）：本地HLS浏览器播放，采用light构建，完整许可已附前端静态许可文件。

## Docker runtime

Docker运行镜像从Debian官方仓库安装FFmpeg（包含libx264）和CA证书。FFmpeg及其编解码器许可、版权说明保留在镜像的 `/usr/share/doc`；对应源码可从Debian包仓库获取。Node/Go仅用于多阶段构建，不复制到运行镜像。
