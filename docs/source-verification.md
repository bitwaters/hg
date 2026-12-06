# 官方视频源验证记录

日期：2026-12-01（UTC）。以下结果为本机实际请求和浏览器观察，不代表所有剧集均可播放。

## 官方网页基线

样本：https://hongguoduanju.com/player/7710503618658454553 ，《初见玫瑰》。

SSR 的 `_ROUTER_DATA.loaderData` 提供：

- `seriesDetail.episode_cnt = 78`
- `seriesDetail.accessible_episode_cnt = 3`
- `seriesDetail.vid_list` 仅 3 个 `v1_...` 不透明 ID
- `protectedPlayback = true`
- HTML 的 `<video src>` 提供 `/video/public/<不透明ID>/360p.mp4`

公开地址的 Range 请求返回 206、`Content-Type: video/mp4`，前 1024 字节包含 MP4 `ftyp`。这仅证明候选媒体可访问，不能证明网页后续集数开放，更不能把 SEO 视频视为完整播放权限。

官方页面公开加载的 `player.f4e4e36f6b.js` 也引用 `seriesDetail`、`video_player_info` 与 `publicVideoSeo`。程序只解析数据，不执行上游 JavaScript。

## 游客设备路线

根据用户提出的 App 游客可看路线，检查并使用非官方 SDK [openhongguo v0.4.1](https://github.com/beilunyang/openhongguo/tree/v0.4.1)。未使用第三方影视解析站。

首次请求实际得到以下响应：

| 阶段 | 官方地址 | 结果 |
| --- | --- | --- |
| 匿名注册 | `https://log5-applog-lq.fqnovel.com/service/2/device_register/` | HTTP 200，设备档案保存成功 |
| 分集目录 | `https://api5-normal-sinfonlinea.fqnovel.com/novel/player/multi_video_detail/player/v1` | HTTP 200，返回全部 78 集，78 集标记 playable |
| 第 6 集播放模型 | `https://api5-normal-sinfonlinea.fqnovel.com/novel/player/multi_video_model/player/v1` | HTTP 200，非空播放模型 |

第 6 集返回 360P、480P、540P、720P、1080P；编码 `bytevc1`，受保护标记为 true，媒体主机 `v3-reading-video.qznovelvod.com`。本记录不包含设备 ID、完整签名 URL 或密钥。

处理链路：

```text
匿名设备档案 → 官方分集接口 → 官方播放模型
→ 官方 qznovelvod CDN → 本地 FFmpeg → H.264/AAC MP4
→ http://127.0.0.1:17890/api/media/<随机标识>
→ 浏览器 HTML5 Video
```

浏览器实际观察到第 8 集正片画面、中文字幕和 2:17 时长，播放计时达到 0:14；界面收到 `playing` 事件。此处确认了实际媒体播放，不只检查接口 200。

## 结论和限制

- 用户提出的匿名设备路线成立：至少这个样本可取得网页试看范围以外的真实分集信息与播放模型，并实际在本机浏览器播放后续集数。
- 目录中 78 集 playable 不等于逐集验证了 78 集；本次不进行整部下载或批量播放。
- 仍需后续观察同一设备长期复用、签名变动、地址过期、其他剧集、不同浏览器和编码。
- 当前为了简单和兼容，先下载并处理单集，非边下边播；优先 540P，缓存及大小有上限。
- 自动换设备被关闭。当前设备受限时会显示错误，而不是不断注册新设备。
