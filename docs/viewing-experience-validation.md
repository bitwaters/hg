# 观看体验优化验证

日期：2026-12-05。变更：`improve-viewing-experience`。

本次压缩首页推荐区，增加横排左右按钮及边缘提示，卡片支持两行标题和完整标题提示，显示实际集数/观看进度。播放器展示来自后端的真实准备阶段、下载字节和等待秒数；本机处理阶段不显示虚假百分比。

## 页面测量

独立无头 Chrome、真实官方推荐、全新浏览器存储：

| 视口 | 优化前首张海报 Y | 优化后首张海报 Y | 推荐区高度 |
| --- | ---: | ---: | ---: |
| 1366 × 768 | 774.5 px | 585.3 px | 460.8 px |
| 390 × 844 | 824 px | 634 px | 500 px |

两个视口均无页面横向溢出。截图和脱敏结果：`.cache/ui-improved/desktop.png`、`mobile.png`、`preparing.png`、`playing.png`、`result.json`。

## 真实播放

《初见玫瑰》官方剧集 ID `7710503618658454553`，第 6 集：

- 收到 `queued → metadata → resolving → downloading → processing → ready`。
- 最终下载 4,728,085 / 4,728,085 字节。
- 返回 `media_ready`，ArtPlayer 正常播放 H.264/AAC，540 × 960，时长 166.649 秒。
- 无页面脚本错误。

首次播放仍需完成整集下载和本机处理。本次改善反馈，没有引入边下边播或下一集预取。

## 自动验证

- Go `go test -race ./...`、`go vet ./...` 通过。
- 前端 7 项单元测试通过：包括跨块中文 NDJSON、截断/错误、旧 JSON 兼容、取消释放读取流。
- 5 项浏览器测试通过：详情不准备视频、收藏持久化、播放与断点恢复、错误重试、首屏密度和翻页、准备阶段与真实百分比、退出取消。
- TypeScript / Vite 构建通过，OpenSpec 严格验证通过。

`/api/inspect` 在游客模式且客户端发送 `Accept: application/x-ndjson` 时同步推送 progress/result/error 行；原有 JSON 调用保持兼容。断开请求会取消原有准备上下文，不创建后台任务或持久化任务队列。
