# 存储接口与数据库适配

本契约属于服务端存储边界，日麻与乐平共用；规则引擎不直接访问数据库。当前存储版本见[版本表](versions.md#当前版本)。memory、SQLite 和 PostgreSQL 使用相同的 `Read(Query)`／`Commit(Transaction)` 契约。表关系、完整字段说明见[数据库设计](database-design.md)。实际建表源码是 [SQLite DDL](../internal/storage/sqlstore/schema.sqlite.sql)和 [PostgreSQL DDL](../internal/storage/sqlstore/schema.postgres.sql)，由适配器嵌入使用，不另维护文档副本。

## 读取与提交

查询必须声明用户、房间、匹配池、场次或调度／恢复范围。每次 SQL 读取在同一只读事务内完成，PostgreSQL 使用 REPEATABLE READ；业务和规则计算在读事务释放后执行。返回值由调用方持有，不共享适配器内部缓冲。

| 路径 | 实际读取 |
| --- | --- |
| 用户快照／房间命令 | 用户资格、房间及相关成员、当前场次；按用户与请求 ID 单独定位 receipt；不扫描其他场次历史 |
| 在线场次 | 当前状态、账户、材料与投影；有进程内可信封存边界时只从数据库读取当前段提交，局末、终态和完整检查重新读取全场原始历史 |
| 匹配 | 指定池的前 256 张未预留票据和到期预留，完整载入选中预留成员；按入队时间、用户 ID 稳定排序 |
| 调度 | 按截止、待消费随机材料和结算确认期限查找活动房间；离线清理另按活动房间分页检查；执行前定向重读 |
| 战绩 | 按用户成员索引和场次 ID 分页选取摘要；现有 HTTP 数组协议不变，宿主仍逐场完整审计本人选中的场次后返回列表 |
| 回放／验证／主动审计 | 授权后的单场原始历史与材料；完整核验不以数据库摘要替代 |
| 恢复 | 读取小型业务元数据，按稳定 ID 每批 256 场读取和验证历史；不一次加载所有场次大载荷 |

批量查询 limit 默认 256、上限 4096，超出范围拒绝。多个查询页分别保持读一致性，不承诺跨页全局快照。短号首次发放按排列进度取候选；全部首次发放后，从最多 256 个冷却到期候选中随机复用，号码不承担认证秘密功能。

提交接收明确的预期版本、业务根变更及新增证据，不接收任意 SQL 或回调。按用户资格、匹配池、房间、场次等稳定顺序检查 CAS；保存房间／成员、场次状态、资格、票据和请求结果，并追加提交、服务事件、材料、账目及审计段。任一冲突、约束失败或取消均整笔回滚。确认丢失可能发生在已提交后，必须先读 receipt，不能盲目重复执行输入。

场次冻结 Binding、Start 和成员创建后不可改变。当前状态可覆盖；历史 Commit、服务事件、随机材料和 receipt 不提供覆盖／删除 API。账户、账目、单局目录是与原始证据同事务保存且可核对的投影。SQL 约束与应用校验共同保证资格／成员双向一致、版本、连续序号和账户守恒；它们不替代规则引擎或防范数据库超级用户改写证据。

时间索引列使用 UTC Unix **纳秒** BIGINT，保留截止前一纳秒、截止时和截止后一纳秒的边界；超出有符号 64 位纳秒范围的时间拒绝。缺省可选时间使用 NULL，原始规则载荷和签名时间不变。金额为有符号 64 位整数；持久化 revision 为正整数且不得超过有符号 64 位上限，与引擎转移 step 分开。

## 适配器与生命周期

- `internal/storage/memory`：类型化内存数据和原子提交，返回独立副本；与 SQL 使用相同的查询范围、版本和投影校验。
- `internal/storage/sqlite`：纯 Go 驱动，普通文件路径；WAL、synchronous=FULL、busy_timeout=5000ms、每个连接启用 foreign_keys，单实例最多一个连接。数据库写入串行，房间规则计算可并行。
- `internal/storage/postgres`：BYTEA 载荷；共享关系存储实现，读取使用 REPEATABLE READ，写入按稳定顺序 CAS。真实数据库验收须使用专用 TEST_DATABASE_URL。
- `cmd/server/storage.go`：选择适配器和管理连接，不支持配置失败后降级内存。

空库在一个事务中创建 21 张表，并在 schema_meta 的 id=1 行保存当前版本标记。已有数据库只接受当前版本与完整表集合；未标记的非空库或其他版本返回 VERSION_UNSUPPORTED，当前版本但缺失结构返回 CORRUPT_STATE。拒绝时不修改原库，不做历史迁移、双写、补号或自动清库。

开发库处理和上线后的历史保留边界见[版本策略](versions.md#开发库重建与发布边界)，具体操作见[运行指南](operations.md)。

## 启动配置

配置可通过 TOML 与环境覆盖，优先级及构建部署见[运行指南](operations.md)。驱动选择与互斥约束如下。

默认 SQLite 文件为 data/mahjong.sqlite，父目录自动创建；新目录权限 0700，新文件 0600，默认目录已加入 .gitignore。使用纯 Go SQLite 驱动，无须 sqlite3 命令或 CGO；依赖版本以根 go.mod 为准。WAL 使用本地文件系统；备份运行中数据库应使用 SQLite 备份流程。

| 配置 | 行为 |
| --- | --- |
| 无 STORAGE_DRIVER 和 DATABASE_URL | 默认 SQLite |
| SQLITE_PATH | 自定义普通文件路径，不是驱动 DSN |
| STORAGE_DRIVER=sqlite | 显式 SQLite，不得提供 DATABASE_URL |
| STORAGE_DRIVER=postgres | 必须有 DATABASE_URL，不得同时提供 SQLITE_PATH |
| 仅 DATABASE_URL | 选择 PostgreSQL |
| STORAGE_DRIVER=memory | 仅 DEV_LOGIN=1，不得提供 SQLITE_PATH 或 DATABASE_URL，重启丢失数据 |

冲突或未知配置直接失败，不降级到内存。生产身份提供方仍未完成。

```sh
DEV_LOGIN=1 make run CONFIG=
DEV_LOGIN=1 SQLITE_PATH=/tmp/mahjong-dev.sqlite make run CONFIG=
DEV_LOGIN=1 STORAGE_DRIVER=memory make run CONFIG=
DEV_LOGIN=1 STORAGE_DRIVER=postgres DATABASE_URL='postgres://user:password@127.0.0.1/mahjong?sslmode=disable' make run CONFIG=
```

## 审计、发牌与机器人

在线只使用进程内已验证的边界省略旧段读取，持久化 `session_audit_segments` 供核对，不能自行建立信任。完整检查必须重读旧段原始字节；冷恢复仍完整重跑，或核验 HMAC 并构建完整 当前链。当前状态、服务事件、余额及目录投影同样要校验。缓存仍保留不可变历史，内存和部分投影校验 CPU 随场次增长，未完成生产容量验收，见[单局分段审计](audit-segmentation.md)。

签名检查点保存在 session_states，与追加证据同事务提交；密钥配置、签名算法及防回滚边界由[审计说明](audit.md#hmac-检查点与快速恢复)统一维护。

发牌保留两次事务：先持久化原随机材料与 pending_hand_id，再消耗材料并追加引擎提交；崩溃后复用原材料。机器人策略及显示名分别保存在房间和冻结场次成员中，实际动作仍形成原始提交，恢复校验策略版本，见[训练说明](training.md)。

## 验证范围

共用契约测试覆盖返回值所有权、定向读取、CAS、空资格版本防 ABA、事务回滚、幂等结果和取消；SQLite 使用真实临时文件验证配置、重开、多实例竞争和宿主恢复。审计篡改测试通过异常读取注入或直接修改 SQL 证据验证，业务写接口保持证据追加约束。最新执行结果见[测试记录](testing/records/2026-11.md)。

PostgreSQL 测试会清空 TEST_DATABASE_URL 指定库的业务表，必须使用可丢弃的专用测试库；未配置时跳过，SQLite 通过不能替代 PostgreSQL 实测。性能／查询计划、生产容量、备份和保留策略仍需独立验收。
