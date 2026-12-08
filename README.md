# 红果 · 私人放映室

个人使用的本地短剧网站。Netflix 启发的深色界面、ArtPlayer 播放器，以及已验证的 Go 游客接入服务。首页、封面、搜索、详情与分集均使用真实官方数据。

## Docker Compose 部署

```sh
git clone https://github.com/bitwaters/hg.git
cd hg
cp .env.example .env
docker compose up -d --build
```

默认仅在宿主机 `http://127.0.0.1:17890` 开放，匿名设备与媒体保存在命名卷中。远程访问、HTTPS反向代理、升级和备份见[部署说明](docs/docker-deployment.md)。

## 本地启动

需要 Go 1.22+ 和带 libx264 的 FFmpeg。已附前端构建产物，正常启动不需要 Node：

```sh
./start.sh
```

打开 http://127.0.0.1:17890 。更改端口：`./start.sh -port 17891`。指定 FFmpeg：`FFMPEG=/绝对路径/ffmpeg ./start.sh`。

本机 `.cache/tools/ffmpeg` 已用于验证；这是本机缓存，不随代码分发，新机器需自行安装兼容 FFmpeg。

## 使用

- **首页**：官网公开热播保留官网顺序，独立游客推荐另列；支持换一批、新推荐提示和自动分页。
- **短剧片库**：自动分页、跨页去重和窗口化渲染；题材候选来自官方剧集搜索，再按真实官方标签筛选，未使用小说分类接口。
- **搜索**：官方剧集搜索，标题匹配与相关结果分区，同名版本按各自 ID 展示；也可粘贴官方 `/player/剧集ID` 链接或数字 ID。
- **详情**：真实标签、目录、收藏、同系列各季、同题材和官方推荐；区分确认的系列关系与可能相关候选，未上线季限制播放。查看详情和切换季资料不会下载视频。
- **播放**：ArtPlayer、竖屏、选集、倍速、画中画/全屏（取决于浏览器）。默认同源HLS渐进交付，首个分段就绪后开始，后续继续生成；首段前失败自动回退整集MP4。设置 `HONGGUO_STREAMING=0 ./start.sh` 可使用旧链路。
- **清晰度与连续播放**：控制栏只展示实际档位，保存偏好与切换进度。独立开关“提前准备下一集”和“自动播放下一集”；稳定播放且缓冲安全后准备完整下一集。MSE 使用持久双槽，当前/下一集按 64/24 MiB 分段字节水位控制下载；原生播放器只做服务端预热。隐藏页面、长暂停、关闭预取或退出会取消下一集需求。详见[统一播放与缓存流程](docs/unified-playback-pipeline.md)。
- **我的片单 / 观看记录**：收藏、进度和偏好保存在当前浏览器。换浏览器、端口、`localhost`/`127.0.0.1` 或清理站点数据后不会自动共享。
- **视频源诊断**：http://127.0.0.1:17890/verify/ 保留原来的公开网页/游客对照工具。

## 架构

```text
React + TypeScript + Vite + ArtPlayer
                 │ 同源 HTTP
Go：目录 / 搜索 / 详情 / 播放 / 本机媒体
                 │
openhongguo：复用匿名设备 → 红果官方服务
                 │
官方 CDN → 受限Range代理/输入块缓存 → 本机FFmpeg → HLS分段 → hls.js/原生HLS
                                                   └→ MP4回退
```

前端源文件在 `frontend/src/`，构建产物在 `web/app/`，由 Go embed 提供。此版采用浏览器存储，未引入云账号或数据库。

## 开发

需要 Node.js 22.12+：

```sh
cd frontend
npm ci
npm run dev
```

开发地址 http://127.0.0.1:5173 ，API 转发到 Go 的 17890 端口；Go 仍需单独启动。更改后端地址：`HONGGUO_BACKEND=http://127.0.0.1:17891 npm run dev`。

修改前端后运行 `npm run build`，再重新启动 Go。Go 使用构建时内嵌文件，不会热读磁盘。`web/app/` 的文件应随源代码保留，正常启动无需 npm。

## 数据与限制

- 本地默认仅监听 `127.0.0.1`，容器通过 `HONGGUO_LISTEN_ADDR=0.0.0.0` 接收容器网络；Compose仍只发布宿主机环回端口。支持 `HONGGUO_PUBLIC_URL` 配置唯一来源，并保留Host/Origin与跨站检查。
- 浏览器通过 HttpOnly / SameSite cookie 持久标识独立游客档案，设备文件在 `.cache/profiles/<随机ID>/device.json`（0600）；刷新和多标签复用，不自动轮换。默认最多256个持久档案、32个可回收 SDK 运行时、64个观看会话；运行时闲置10分钟回收但不删除设备身份，档案闲置30天在下次访问或启动时清理；页脚可重置推荐身份，保留收藏和观看记录。旧 `.cache/anonymous.json` 留给命令行诊断。
- `.cache/media/` 使用十进制 GB：总上限 26、压力线 24、回收到 21；完整输出 22 / 统一输入 3 / 推荐首段 1 为软目标，生产预留计入总量。每 30 秒维护，心跳只更新内存。网络 4、官方解析 2（模型返回立即释放）、转码 1、remux 1；最多8个不同资产等待生产，排队不预留输出空间，不设后台带宽限速。详见[统一播放与缓存流程](docs/unified-playback-pipeline.md)。
- 元数据缓存 TTL 为 5 分钟，最多 40 项；失败不伪装成空列表。
- 浏览器 `localStorage` 的 `hongguo.library.v1` 保存最多 200 部收藏、40 部最近观看，只保存元数据、集数、时间和偏好，不保存临时播放地址、设备身份或密钥。
- 默认最高可用画质（`best`），保留用户手动选择；所选档位缺失时回退实际最高并提示。浏览器经 MSE/MediaCapabilities 确认后，HEVC Main 8-bit（≤1920×1920、≤60fps）/AAC 优先原编码重封装；其他客户端使用 H.264/AAC 兼容输出。解码失败单向回退，不降低源分辨率，保留既有 H.264 缓存；单集输入 512 MiB、时长 600 秒，超限明确报错；按模型和源大小动态预留，拒绝截断输出。HLS/MP4 复用已验证输入和兼容性探测，完整 HLS 可直接封装为 MP4。仅支持已验证的 `*.qznovelvod.com` 单文件视频；电影独立音轨、DASH/HLS 尚未接入。
- HLS首段可播放后继续生成后续分段；尚未生成的位置需要等待，播放器进度条范围在生成期间逐步扩展。冷首播仍包含官方接口及首段处理时间，不承诺零等待。MSE 路径复用已解码备用播放器并保留旧帧至新首帧；原生 HLS 仍需换源解码。
- 官网热播与客户端游客推荐是不同入口，各自保留官方顺序，未证明算法相同。当前没有已验证的官方观看行为回传，本地收藏和观看记录不会冒充已同步到官方推荐算法。
- 完整HLS包可跨服务重启复用，保持浏览器档案隔离；完整 MP4 同样可恢复。持久索引不保存CDN地址、设备签名或媒体密钥。限流、认证、拒绝或空响应会明确显示。
- 为 ArtPlayer 和动态排版允许 inline style；脚本和 API 仍仅同源，没有依赖第三方播放器 CDN。

## 检查

```sh
GOCACHE="$PWD/.cache/go-build" GOPATH="$PWD/.cache/go" go test -race ./...
GOCACHE="$PWD/.cache/go-build" GOPATH="$PWD/.cache/go" go vet ./...
openspec validate progressive-playback --strict
cd frontend
npm test
npm run build
```

浏览器测试使用独立无头浏览器，不读取用户资料。默认使用本机 Google Chrome，可用 `BROWSER_PATH` 覆盖。先准备自动化专用合成片（不进入产品）：

```sh
../.cache/tools/ffmpeg -hide_banner -loglevel error -y -f lavfi -i testsrc2=size=360x640:rate=24 -f lavfi -i sine=frequency=440:sample_rate=44100 -t 24 -c:v libx264 -preset ultrafast -pix_fmt yuv420p -c:a aac -movflags +faststart /tmp/hongguo-ui-test.mp4
mkdir -p /tmp/hongguo-hls-fixture
../.cache/tools/ffmpeg -hide_banner -loglevel error -y -i /tmp/hongguo-ui-test.mp4 -c:v libx264 -preset ultrafast -force_key_frames 'expr:gte(t,n_forced*2)' -c:a aac -f hls -hls_time 2 -hls_list_size 0 -hls_playlist_type event -hls_segment_type fmp4 -hls_fmp4_init_filename init.mp4 -hls_segment_filename /tmp/hongguo-hls-fixture/seg%06d.m4s /tmp/hongguo-hls-fixture/index.m3u8
TEST_BASE_URL=http://127.0.0.1:17890 npm run test:browser
```

真实源冒烟验证（会查询目录并准备《初见玫瑰》第 6 集）：

```sh
TEST_BASE_URL=http://127.0.0.1:17890 node scripts/live-smoke.mjs
```

截图和脱敏结果在 `.cache/ui/`。详见 [本次验证](docs/netflix-player-validation.md) 及 [最初来源记录](docs/source-verification.md)。

页面优化验证见 [观看体验验证](docs/viewing-experience-validation.md)。运行 `node scripts/experience-smoke.mjs` 可复查真实阶段及桌面/手机首屏，结果写入 `.cache/ui-improved/`；此脚本默认连接 17891，可用 `TEST_BASE_URL` 覆盖。

## 诊断命令

渐进播放本轮实测及能力边界见 [分段播放验证](docs/progressive-playback-validation.md)。在 `frontend/` 运行 `TEST_BASE_URL=http://127.0.0.1:17890 node scripts/progressive-smoke.mjs` 测量冷首播、预热切集、跳集与清晰度切换。

完整结果见 [个人找剧与连续播放验证](docs/personal-discovery-validation.md)。在 `frontend/` 运行 `node scripts/personal-smoke.mjs` 可重跑真实源连续播放验证（默认17891，支持 `TEST_BASE_URL`）。

```sh
./start.sh -inspect 7710503618658454553 -mode guest -episode 6
./start.sh -inspect 7710503618658454553 -mode web
```

输出脱敏 JSON。命令行产生的本地媒体路径不能跨进程复用。游客诊断需要媒体目录锁；服务运行时请使用网页 `/verify/`，或先停止服务再执行游客诊断命令。

## 依赖与参考

- [openhongguo v0.4.1](https://github.com/beilunyang/openhongguo/tree/v0.4.1)：匿名 Go SDK，Apache-2.0。
- [ArtPlayer 5.4.0](https://github.com/zhw2590582/ArtPlayer)：MIT，通过 npm 固定版本构建进同源静态文件。
- React 19.2.0、Vite 7.2.2、TypeScript 5.9.3，版本和锁文件固定。
- [Fakeflix](https://github.com/Th3Wall/Fakeflix)：仅作为布局与交互参考，没有复制其源码、Netflix 标志、音效或影片素材。
- 工具来源与许可见 [THIRD_PARTY.md](THIRD_PARTY.md)。

这是非官方个人播放器，内容权利归原权利人所有。已验证的样本不代表所有剧集或后续接口持续可用。

当前观看优先的缓存和连播策略见 [设计与运行说明](docs/watch-session-playback.md)。此前缓存文档中的预算和预热调度以此为准。

最新流程及参数以[统一播放、生产与缓存](docs/unified-playback-pipeline.md)为准。

## 容量调度

`HONGGUO_PROFILE_LIMIT=256`、`HONGGUO_RUNTIME_LIMIT=32`、`HONGGUO_SESSION_LIMIT=64` 和 `HONGGUO_WAITING_ASSETS=8` 可经 Compose 环境变量调整。档案容量不等于可同时冷启动的人数；2C 上仍保持重转码单路。

完整缓存中有 2GB 软目标用于热门首集，候选来自当前浏览器提供的官方推荐列表，按推荐位置与实际观看/命中热度选择。只利用空闲生产能力，当前集与确认的下一集抢占后台；观看完整缓存本身不会阻止预热。中断保留可用前缀和验证后的输入，并逐步延长重试间隔。没有后台带宽限速。

`/api/cache-status` 提供排队角色、重封装与转码次数、完整命中率、平均排队耗时、生产速度和磁盘分类。冷启动测试必须分别标明服务端就绪、浏览器实际首帧与外网条件。HEVC 能力未知时保守转码；普通 HTTP 地址若浏览器禁用 MediaCapabilities，会继续使用兼容路径，建议在有域名时配置 HTTPS 以获得完整浏览器能力。

## 首页加载与推荐换批

首页最近一次展示数据在当前浏览器保留最多24小时，刷新时先显示、后台正常更新；不保存Cookie、设备标识、推荐游标或会话。推荐摘要不等待整批分类查询，首次启动还可先显示官网热播作为主视觉。

官网热播保持官网顺序；真人/漫剧类型从官方剧集元数据异步补齐，缺失时不猜测，不显示笼统的“类型待确认”占位。公共分类缓存最多1000条、6小时，未知类型5分钟；每批最多24个、并发2个，观看与详情期间暂停前端分类补充。完整剧集详情只在请求它的浏览器档案内复用，不跨档案共享播放权限。

“换一批推荐”位于游客推荐标题旁，使用当前官方分页游标、跳过重复结果（最多3批）；如果没有新内容会明确提示并保留当前列表。不会重注册设备或本地乱序冒充新推荐。

2026-12-08验证：真实官网热播前五项补齐为漫剧，官方后续分页换批有不同内容；本地新会话约2.9秒显示主视觉（推荐API本身约14秒），已有数据刷新在推荐请求被人为延迟2.5秒时约33ms显示主视觉。以上是本地测量，线上表现仍取决于网络。Go race/vet、21项前端单元测试与浏览器回归通过。
