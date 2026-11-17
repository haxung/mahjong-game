# 版本绑定与升级

首次正式版本为 `v1.0.0`，发布标识保存在根目录 [VERSION](../VERSION)。客户端、服务端、规则及存储以本版本建立首个正式基线，不保留开发期实现、协议别名、旧 schema 解码或数据迁移分支。版本标记不代表生产鉴权、容量和所有专项验收已完成，能力及剩余工作见[功能状态](features.md)和[后续计划](roadmap.md)。

## 当前版本

| 内容 | 当前值 |
| --- | --- |
| 项目发布／客户端命令及 WS 认证协议 | v1.0.0 |
| 前端 npm 包 | 1.0.0（npm SemVer 格式） |
| 公共引擎 API／发牌协议 | engine-api/v1.0.0 ／ hand-id/v1.0.0 |
| 日麻玩法／引擎／计算契约 | riichi-modern/v1.0.0 ／ v1.0.0 ／ v1.0.0 |
| 日麻实现／状态／事件／玩家视图 | riichi/v1.0.0 |
| 日麻计分／支付明细 | riichi/score-breakdown/v1.0.0 ／ riichi/settlement-breakdown/v1.0.0 |
| 乐平玩法／引擎 | leping/v1.0.0 ／ v1.0.0 |
| 乐平实现／状态／事件／玩家视图 | leping/v1.0.0 |
| 音材清单 | v1.0.0 |
| 通用牌例记法 | mahjong-notation/v1.0.0 |
| 发牌承诺 | mahjong/deal-commitment/v1.0.0 |
| 审计报告与链／签名检查点 | mahjong/session-audit/v1.0.0 ／ mahjong/audit-checkpoint/v1.0.0 |
| 机器人策略 | riichi-efficiency/v1.0.0 ／ leping-shape/v1.0.0 |
| 存储 schema_meta.version | v1.0.0（TEXT） |
| 本地构建镜像 | mahjong-server:v1.0.0 |

`/v1` 是 HTTP 路由的主版本前缀，命令及认证信封的 `protocol_version` 必须为 `v1.0.0`；不接受开发期的 `"1"`。第三方依赖、工具链、容器基础镜像及外部标准保留各自版本。revision、generation、hand_id 等业务序号不属于发布版本。历史测试记录保留当次版本，不重写为本次验收证据。

## 严格场次绑定

场次保存完整 Binding：规则 ID／版本、规范化配置及摘要、API 和各 schema、implementation_id、artifact_digest。摘要分别来自 `rules/riichi/manifest_gen.go` 与 `rules/leping/manifest_gen.go` 中各自的源码清单，覆盖规则包本层非测试 Go 源码、共享 `rules/tiles` 和 `pkg/engineapi`，不包含后端、传输、存储、测试及文档。

`backend.NewRegistry(engines)` 为每个 engine_id 注册唯一默认实现；描述必须有 implementation_id 和当前发牌协议。不接受同一引擎 ID 的第二个实现。只有完整描述与已保存绑定一致才执行，不以当前版本或摘要替换未知绑定。

Recover 检查等待房间、匹配票据和全部场次。不支持的引擎身份或 schema 返回 VERSION_UNSUPPORTED，拒绝恢复，不改写结算、承诺或审计证据。当前版本产生的进行中场次可恢复，已完成场次可本人视角回放。

## 开发库重建与发布边界

本版本只接受上述存储格式、完整表集合、当前实现绑定和当前审计链。开发期数据库与绑定不迁移、不自动改写。SQLite 停机后更换文件路径，或保留原数据库及其 WAL／SHM 后另建空库；Compose 使用新的数据卷，操作见[运行指南](operations.md)。PostgreSQL 使用新的空数据库。程序不自动删除记录，不在启动时清库。

正式发布后，玩法或执行／编码变更必须升级对应契约版本，并在部署前决定保留原执行能力或提供经验证的迁移方案。默认版本升级不得改变已有场次的绑定、结算及验证材料，也不能通过重生成旧摘要绕过检查。历史保留的待完成事项见[后续计划](roadmap.md)。

## 清单检查

```sh
make manifest-check
# 仅在有意改变规则源码或依赖，并评估版本和数据影响后：
make manifest
make check
make test-race
```

后端修改无需更新规则清单。`make check` 只验证清单，不自动改写。回归检查规则摘要与后端源码分离、严格注册和绑定拒绝、不支持的存储版本拒绝且不改写、当前场次重启后视图／承诺／回放一致。

## 机器人策略绑定

机器人策略不进入规则实现清单，由场次 Member.bot 固定策略 ID，版本见上表。恢复要求相同策略 ID 可用；回放与审计执行已保存的规则输入，不重新推理。bot 字段仅在有机器人时保存，详细约定见[训练说明](training.md)。

## 当前视图契约

日麻与乐平的观察字段分别由各自[引擎契约](README.md#主题入口)定义，展示约定见[客户端说明](client.md)。客户端快照与回放共用投影入口，只接受上述当前视图版本，未知版本明确拒绝。
