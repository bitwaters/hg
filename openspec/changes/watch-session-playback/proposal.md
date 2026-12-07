## Why
自动连播销毁下一集的已缓冲视频，且下一集被当作普通后台预热阻塞。需要围绕当前观看窗口安排资源和复用浏览器缓冲。

## What Changes
- 当前、下一集、上一集滚动窗口；观看时停止其他剧的视频预热。
- 下一集独立缓冲并复用同一视频和 MediaSource 交接；真实缓冲就绪后提示。
- 下一集任务独立优先级、单重转码资源限制、当前低缓冲时暂停下一集网络。
- 完整视频 22 GiB、输入工作 3 GiB、闲时首段 1 GiB 的软预算，24/21 GiB 清理水位。

## Capabilities
### New Capabilities
- `watch-session-playback`: 当前剧集优先的有界连续播放。
### Modified Capabilities
无。

## Impact
Go 媒体协调器、预热和缓存策略；React Watch 和 HLS 生命周期；回归与连播测试。不变更官方授权和最高画质默认值。
