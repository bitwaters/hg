## Why

官方游客视频源已验证，现有页面仍是诊断工具。个人追剧需要能找剧、查看详情、连续观看及恢复进度的正式网页，并采用用户选择的 Netflix 风格和 ArtPlayer。

## What Changes

- 创建深色推荐首页、题材浏览、搜索、详情弹窗、收藏和继续观看。
- 以 ArtPlayer 提供竖屏播放、选集、倍速、连续播放、续播和明确的加载/失败状态。
- 保留 Go 后端与既有游客媒体链路，新增只读取真实官方数据的目录 API。
- 前端使用 React、TypeScript、Vite，构建产物由 Go 同源提供；个人数据保存在浏览器。
- 保留原验证页面作为单独工具入口，不用诊断信息干扰追剧主流程。

## Capabilities

### New Capabilities
- `drama-library`: 推荐、题材、搜索与详情的真实内容浏览。
- `personal-watch`: ArtPlayer 播放、选集、收藏及本机续播。

### Modified Capabilities

无。

## Impact

新增前端工程及构建产物、目录接口、用户界面与测试。新增 npm 依赖；不引入第三方影视数据、云账号或服务器部署，不复制 Netflix 商标及素材。
