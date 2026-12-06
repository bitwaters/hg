## Why

项目需要在个人服务器上通过 Docker Compose 可重复部署，并发布到用户指定的空 GitHub 仓库。现有环回绑定及端口校验尚不能适配容器和 HTTPS 反向代理。

## What Changes

- 多阶段构建前端与 Go，运行镜像包含 FFmpeg，使用非 root 用户和持久缓存卷。
- Compose 健康检查、资源/日志限制、自动重启，默认宿主机仅本地开放端口。
- 可配置监听地址和唯一公网来源，保留 Host/Origin 校验，HTTPS 部署使用 Secure Cookie。
- 部署、升级、备份和反向代理说明；排除设备档案、缓存与环境密钥后推送用户指定仓库。

## Capabilities

### New Capabilities
- `container-deployment`: 容器运行、持久化、健康与受信来源配置。

### Modified Capabilities

无。

## Impact

Dockerfile、Compose、运行配置、HTTP 校验和部署文档；本地启动默认行为保持兼容。
