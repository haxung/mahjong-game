# 构建、配置与运行

本文说明客户端和 Go 服务的构建、配置与运行；规则引擎随 Go 服务装配，不单独启动。当前部署方式为单节点开发接入，只有开发身份提供方；发布待办见[后续计划](roadmap.md)。

## 本机构建与安装

联合开发启动适用于 Linux，需要 Bash >=4.3、setsid（util-linux）、GNU Make、Go（见 [go.mod](../go.mod)）和 Node/npm（见[客户端要求](client.md#本地启动)）。

```sh
./build.sh
# 或指定后端配置：
./build.sh -config /absolute/path/config.toml
```

脚本先执行 `make build`，缺少 `web/node_modules` 时执行 `make web-deps`，然后同时启动后端二进制和 Vite。前端默认监听 `0.0.0.0:5173`，本机访问 `http://127.0.0.1:5173`，局域网设备访问 `http://本机局域网IP:5173`；可用 `WEB_HOST=127.0.0.1 ./build.sh` 限制为本机。后端保持回环监听，由 Vite 代理 HTTP／WebSocket。Ctrl+C 或任一服务退出时终止两组服务进程。脚本从任意目录调用都会切换到仓库根目录，配置、数据和日志的相对路径以此为准。

无参数时使用 `CONFIG` 环境变量（默认 `config.example.toml`，空值表示内置默认值）；显式参数全部传给后端。依赖锁文件变化后执行 `make web-deps` 重新安装。前端 `WEB_HOST`、`WEB_PORT`、`API_TARGET` 见[客户端配置](client.md#本地启动)；自定义后端监听地址时同步设置 `API_TARGET`。

Go 测试使用 `./test.sh`，可追加 `PACKAGES=./cmd/server` 等 Make 参数；完整门禁和专项检查见[开发规范](development.md#统一命令入口)。

仅构建及直接运行后端：

```sh
make build
cp config.example.toml config.toml
./bin/mahjong-server -config config.toml
```

`make run` 使用示例配置启动后端；`make run CONFIG=/path/config.toml` 指定配置，`make run CONFIG=` 使用内置默认值。`CGO_ENABLED=0 make build` 可构建纯 Go 二进制。构建不执行测试。

安装到当前用户目录：

```sh
make install
~/.local/bin/mahjong-server -config /absolute/path/config.toml
```

`PREFIX` 默认 `$HOME/.local`，支持 `PREFIX=/usr/local` 和打包用 `DESTDIR`。安装复制可执行文件及[项目和第三方许可证](../licenses/README.md)，配置自行保存；直接运行二进制时，相对数据和日志路径以当前工作目录为准。

### 启动排错

使用 `./build.sh` 或 `bash build.sh`，脚本需要 Bash。报错包含 `storage failed (VERSION_UNSUPPORTED)` 时，表示已有数据库格式不受支持；`recovery failed (VERSION_UNSUPPORTED)` 也可能来自旧场次绑定。不要仅修改库内版本标记或删除原库。开发环境可指定一个尚未使用的新 SQLite 路径：

```sh
SQLITE_PATH=data/mahjong-v1.0.0.sqlite ./build.sh
```

该命令通过环境变量覆盖配置中的 sqlite_path，保留原库；需要重复使用时，将新路径保存到自己的配置文件。若所选文件已有旧绑定，应再选未使用的路径，数据处理边界见[版本策略](versions.md#开发库重建与发布边界)。

## 配置

`-config PATH` 显式加载 TOML，文件不存在、未知字段或类型错误会拒绝启动。不传时使用内置默认值，再读取环境覆盖；没有隐式查找配置文件。修改后需要重启。

| TOML | 默认值 | 环境覆盖 |
| --- | --- | --- |
| listen_addr | 127.0.0.1:8080 | LISTEN_ADDR |
| dev_login | false | DEV_LOGIN（1/0、true/false） |
| bot_delay | 500ms；0～2s，机器人思考节奏 | BOT_DELAY |
| storage_driver | 自动选择：有 URL 用 postgres，否则 sqlite | STORAGE_DRIVER |
| sqlite_path | SQLite 适配器默认 data/mahjong.sqlite | SQLITE_PATH |
| database_url | 空 | DATABASE_URL |
| audit_checkpoint_key | 空，禁用签名快速恢复 | AUDIT_CHECKPOINT_KEY |
| room_codes.issue_length | 6；可用 5/6/7/8，仅影响新房间 | ROOM_CODE_LENGTH |
| room_codes.reuse_delay | 24h；正的 Go duration 字符串，关闭时固定截止 | ROOM_CODE_REUSE_DELAY |
| log.level | info | 无 |
| log.file | 空，仅 stderr | 无 |
| log.max_size_mb | 100 MiB | 无 |
| log.max_backups | 5 | 无 |
| log.max_age_days | 7 天 | 无 |
| log.compress | true | 无 |

环境变量存在即覆盖（包括空字符串），优先级高于 TOML。密钥与数据库凭据通过环境注入，避免提交到仓库；检查点密钥要求见[审计文档](audit.md)。日志级别支持 zap 的 debug/info/warn/error/dpanic/panic/fatal，轮转大小必须正数，保留数和天数不能为负数，0 表示对应保留限制不生效。示例开启开发登录和轮转文件；无配置启动则不开放登录。数据库驱动约束见[存储文档](storage.md#启动配置)。

开发登录开启时，进程仍要求 literal loopback 监听。H5 页面与 API 使用同源反向代理，避免浏览器跨域；服务未开放 CORS，不支持将任意跨域 Origin 加入白名单。

## Docker 镜像与 Compose

镜像同时包含前端静态产物、Go 后端和 nginx，无需启动 Vite 或额外网关容器。单独运行：

```sh
make docker-build
docker run --rm --init -p 127.0.0.1:8080:8081 \
  -v mahjong-data:/app/data -v mahjong-logs:/app/logs mahjong-server:v1.0.0
```

浏览器访问 `http://127.0.0.1:8080`。容器入口同时管理 nginx 和后端，收到终止信号或任一服务退出时停止另一服务。可在镜像名后传入 `-config /app/config.toml` 等后端参数；自定义配置通过只读卷挂载，后端需保持 `127.0.0.1:8080` 监听以匹配镜像内 nginx。默认配置开启开发登录，只适合开发接入。

Compose 启动方式：

```sh
make compose-up
# 启用 Prometheus：
docker compose --profile monitoring up -d --build
# 查看运行日志：
docker compose logs -f backend
# 停止，保留持久化卷：
make compose-down
```

页面及 API 为 `http://127.0.0.1:8080`，监控 profile 的 Prometheus 为 `http://127.0.0.1:9090`。backend 容器内 nginx 在 8081 提供前端静态文件、单页路由回退，并将 `/v1/` HTTP／WebSocket 和 `/healthz` 转发至后端回环地址；宿主只向回环地址发布开发入口。容器以专用非 root 用户 mahjong（UID/GID 1000:1000）运行。nginx 保留浏览器 Host 并转发 Upgrade，支持同源 WS；浏览器 Origin 检查保持启用。React 静态产物在镜像构建时生成并复制到 `/app/web`，无需宿主挂载 web/dist。

持久化及配置挂载：

| Compose 卷／文件 | 容器路径 | 内容 |
| --- | --- | --- |
| mahjong-data | /app/data | SQLite 数据库及 WAL／SHM 文件 |
| mahjong-logs | /app/logs | 后端轮转日志 |
| 可选只读配置挂载 | /app/config.toml | 替换镜像内示例配置 |

`make compose-down` 保留命名卷。Compose 的实际卷名默认带项目前缀，与上面的 `docker run` 示例不会自动共用；切换运行方式时应核对实际卷名。使用宿主目录替代命名卷时，目录须允许 UID/GID 1000 写入；更改镜像运行用户不会自动调整已有文件所有者。

Dockerfile 分别构建前后端，固定工具链版本；运行层包含 nginx、CA 证书和进程分组工具。构建网络需要代理时，可用 `DOCKER_BUILD_FLAGS` 传入 Docker 构建选项，例如 `make docker-build DOCKER_BUILD_FLAGS=--network=host`（适用于支持 host 构建网络的环境）；代理可通过 Docker 的标准 HTTP_PROXY/HTTPS_PROXY 构建参数转发，不写入镜像或仓库。当前镜像的默认配置用于开发。正式部署需补齐生产鉴权、HTTPS/WSS 及监控访问隔离。Compose 的 9091 仅供内部 Prometheus 抓取，不映射到宿主；面向客户端的 8081 拒绝 `/metrics`。不要将开发端口映射改为公网。

不支持的存储格式或引擎绑定会拒绝启动，不改写原数据。开发库需更换时，先停止服务；SQLite 更换 sqlite_path，保留旧库时同时保留 WAL／SHM；Compose 使用新的数据卷，PostgreSQL 使用新的空数据库。程序不自动重建或删除实际数据库，版本边界见[版本策略](versions.md#开发库重建与发布边界)。

## 日志与指标

zap 输出 JSON 到 stderr；配置 `log.file` 时同时写入 lumberjack 轮转文件。单个文件最多约 max_size_mb MiB，按大小轮转，备份按数量、天数清理并可 gzip 压缩；不是按天强制定时轮转。文件仅由单进程写入，避免多个实例共享同一路径。日志记录启动就绪、失败阶段、关闭、HTTP 路由模板、状态、耗时、已解码命令类别及结果码、调度失败类型。不会记录 Authorization、URL 查询串、请求正文、手牌、种子、盐或数据库连接串。监听错误会记录地址和底层网络原因，其他内部错误只输出类型、阶段及业务码，以免驱动错误带出凭据；定位存储故障时结合数据库自身日志。

`GET /metrics` 是 Prometheus 文本接口，不需要业务令牌，直接访问后端时必须由部署网络隔离。指标经 OpenTelemetry Metrics SDK 和 Prometheus exporter 产生，未启用 OTLP 日志、链路追踪或远程日志收集。Go/进程指标来自 Prometheus collectors。

| 指标 | 含义／标签 |
| --- | --- |
| mahjong_http_requests_total | 完成的 HTTP 请求数；route/method/status |
| mahjong_http_duration_seconds | HTTP 耗时直方图，同上标签 |
| mahjong_commands_total | HTTP/WS 已解码命令结果；command/code |
| mahjong_scheduler_errors_total | 调度失败次数（取消不计） |
| go_* / process_* | Go runtime 与进程资源指标 |

WS 的 HTTP 计数和耗时在连接断开后记录，表示连接生命周期；WS 内每条命令单独计入 commands。幂等重试也计数，不能当作唯一业务动作数。未知命令归入 unknown，未知 HTTP 方法归入 OTHER，未匹配路由归入 unmatched；URL 参数和用户 ID 不作标签。业务拒绝仍可为 HTTP 200，排错应看命令 code，不能仅看 HTTP 5xx。

Prometheus 查询例子：

```promql
sum by (command, code) (rate(mahjong_commands_total{code!="OK"}[5m]))
rate(mahjong_scheduler_errors_total[5m])
histogram_quantile(0.95, sum by (le, route) (rate(mahjong_http_duration_seconds_bucket[5m])))
```

依赖固定在根 go.mod/go.sum：zap 替代标准 log 以提供结构化字段，lumberjack 负责文件保留策略，go-toml/v2 严格解析 TOML，OTel SDK/exporter 实现指标管线，Prometheus client 提供抓取处理器和运行时指标，httpsnoop 保留 WebSocket 所需 Hijacker 接口。未手写解析器、轮转器及 ResponseWriter 包装，避免协议和并发边界遗漏。API 接入见[客户端 API](api.md)。

短号容量指标 `mahjong_room_codes{length,state}` 按 5/6/7/8 位报告 fresh（从未使用）、active、cooling、reusable；`mahjong_room_code_conflicts_total{length}` 报告本进程创建房间的 CAS 重试。发号失败可通过 commands 的 room.create／ROOM_CODE_UNAVAILABLE 统计。只按长度与状态聚合，不暴露实际号码；抓取通过 SQL 聚合短号及发号池计数，不读取场次历史，需结合容量实测设置抓取频率。扩容可将 ROOM_CODE_LENGTH 改为 7 或 8 后重启，原号不变，详见[标识说明](room-identifiers.md)。
