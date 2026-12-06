# Docker Compose 部署

适用于个人的2C4G服务器，预留30GiB用于媒体缓存。Docker镜像包含前端、Go服务及带libx264的Debian FFmpeg；服务器无需另外安装Go、Node或FFmpeg。构建支持宿主机的Linux amd64/arm64架构。

## 首次启动

安装Docker Engine和Compose插件后执行：

```sh
git clone https://github.com/bitwaters/hg.git
cd hg
cp .env.example .env
docker compose up -d --build
docker compose ps
docker compose logs --tail=50 hongguo
```

默认地址为 `http://127.0.0.1:17890`，仅宿主机本地可访问。远程电脑可以使用SSH隧道：

```sh
ssh -L 17890:127.0.0.1:17890 user@your-server
```

然后在电脑浏览器打开 `http://127.0.0.1:17890`。首次构建需要下载基础镜像、npm/Go依赖和FFmpeg；构建阶段可能比运行时更耗CPU/内存，不计入服务3GiB限制。2C4G上避免同时运行其他重任务。

更改宿主机端口时同步修改 `.env` 中两项，例如：

```dotenv
HONGGUO_PORT=18888
HONGGUO_PUBLIC_URL=http://127.0.0.1:18888
```

执行 `docker compose up -d` 应用配置。使用明确配置的PUBLIC_URL访问，其他Host会被拒绝。

## 域名与HTTPS

需要通过公网IP直接访问时，只修改服务器未纳入Git的 `.env`，不要修改 `compose.yaml`：

```dotenv
HONGGUO_BIND_ADDR=0.0.0.0
HONGGUO_PORT=17890
HONGGUO_PUBLIC_URL=http://104.233.234.113:17890
```

这里的IP替换为实际服务器IP。直接公网访问会公开应用，当前应用没有内置访问认证；个人使用优先选择SSH隧道或带认证的HTTPS反向代理。

使用宿主机上的Nginx等反向代理处理HTTPS和访问认证，后端端口保持127.0.0.1。将 `.env` 设置为：

```dotenv
HONGGUO_PORT=17890
HONGGUO_PUBLIC_URL=https://hg.example.com
```

下面是Nginx示例；证书和密码文件需由服务器管理员准备，示例路径替换为实际路径：

```nginx
server {
    listen 443 ssl;
    server_name hg.example.com;
    ssl_certificate /etc/letsencrypt/live/hg.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/hg.example.com/privkey.pem;

    auth_basic "Private player";
    auth_basic_user_file /etc/nginx/hongguo.htpasswd;

    location / {
        proxy_pass http://127.0.0.1:17890;
        proxy_set_header Host $http_host;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_http_version 1.1;
        proxy_buffering off;
        proxy_read_timeout 180s;
    }
}
```

生产环境使用单一根域名来源，不支持部署在 `/hongguo/` 等路径下。后端按显式PUBLIC_URL校验Host/Origin，不根据任意客户端提供的Forwarded头建立信任；HTTPS配置会设置Secure浏览器档案Cookie。访问认证放在反向代理，应用自身没有账号密码登录。

如果反向代理本身也在容器内，需要将两个服务接到同一个Docker网络并使用 `http://hongguo:17890` 访问后端；同时保留原始Host。默认Compose不发布任意公网接口，不能把代理容器中的127.0.0.1当成宿主机。

## 持久化、资源与升级

- 默认命名卷 `hongguo_cache` 挂载 `/app/.cache`，保存媒体、匿名设备和浏览器档案。前端收藏/进度仍在各浏览器localStorage。
- 不将本机 `.cache`、`.env`、设备文件或Cookie构建进镜像，也不随Git发布。容器UID/GID为10001，首次创建命名卷自动取得目录所有权；不要直接改成未授权写入的root属主绑定目录。
- 服务限制为2CPU、3GiB内存、128进程；Go内存软限制1536MiB，为FFmpeg和系统保留余量；根文件系统只读，临时目录128MiB。日志最多3×10MB。
- 缓存应用预算26GiB，24→21GiB回收，结合真实磁盘余量；默认命名卷不是文件系统配额。需要硬性30GiB限制时，将Docker数据目录/该卷放在有配额或独立空间的文件系统上。容器镜像、构建缓存和Docker日志也消耗系统盘空间。
- 只运行一个实例读写同一缓存卷；媒体目录进程锁会拒绝第二个实例。
- 健康检查每30秒执行 `hongguo -healthcheck`，不会注册游客设备；正常启动无须请求官方源即可健康。

升级：

所有源码和Compose改动必须先在本地修改、测试、提交并推送到GitHub；服务器只通过 `git pull --ff-only` 获取版本，再构建部署。部署差异只放在未跟踪的 `.env`。若 `git status --short` 出现受版本控制文件改动，应先备份并核对差异，避免在服务器继续积累代码补丁。

```sh
git pull --ff-only
docker compose up -d --build
docker compose ps
```

停止：`docker compose down`。正常down、重启及重建保留命名卷。`docker compose down -v` 会删除媒体和设备身份，日常更新不要使用。

## 备份

在仓库目录运行，备份卷时先停止服务，避免备份中途索引与分段变化：

```sh
mkdir -p backups
docker compose stop hongguo
docker compose run --rm --no-deps --user 0:0 --entrypoint tar hongguo -C /app/.cache -czf - . > backups/hongguo-cache.tar.gz
docker compose start hongguo
```

备份包含匿名设备和浏览器身份，按私密文件保管，不要提交到仓库。恢复必须使用相同卷、停止主服务，并在恢复后确认10001:10001所有权；勿同时启动两个媒体服务。浏览器localStorage的收藏/进度不在这个卷中。

## 检查与排障

```sh
docker compose config --quiet
docker compose exec hongguo /usr/local/bin/hongguo -healthcheck
docker compose exec hongguo ffmpeg -hide_banner -encoders
docker compose logs --tail=100 hongguo
```

- 403：PUBLIC_URL与实际浏览器来源/反代Host不一致；修改配置后重建容器配置。
- unhealthy：先查看应用日志，检查卷可写性和PUBLIC_URL格式。
- 空间不足：检查宿主机剩余空间、Docker镜像/构建缓存占用，现有播放保护不会为了腾空间强制删除活动媒体。
- 连接或源错误：容器必须能访问官方接口/CDN，CPU或网络限制仍可能造成冷启动等待。仅服务健康不代表某一剧集官方源可用。

## 本轮验证

已在本机OrbStack的独立Compose项目上构建并启动Linux arm64镜像，容器健康、运行用户10001:10001、根目录只读，FFmpeg包含libx264。健康检查启动时未创建任何浏览器档案。

真实官方源验证：1080p冷首段4761ms，Chrome预热后首个解码画面604ms，保持同一URL补齐整集。独立浏览器验证前404，完成自己的官方验证后200并复用媒体；浏览器/媒体生产错误均为0。初次请求遇到网络错误，DNS/TLS复查恢复后重试通过；服务器网络可达性仍需在实际部署环境验证。以上为一次本机样本，不作为远程服务器延迟承诺。

容器重启后仍保留4个测试档案和1个完整媒体包，命名卷探针校验通过，健康检查恢复。脱敏报告位于本机 `.cache/docker-validation/result.json`，不随Git发布。
