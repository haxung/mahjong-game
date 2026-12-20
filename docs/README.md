# 文档索引

项目由客户端、服务端和规则引擎层组成。本文提供阅读入口及资料维护规则，项目简介与启动方式见[根 README](../README.md)。

## 阅读路径

| 目的 | 建议顺序 |
| --- | --- |
| 了解项目 | [功能状态](features.md) → [项目架构](architecture.md) → [后续计划](roadmap.md) |
| 开发客户端 | [客户端说明](client.md) → [客户端 API](api.md) → [通信与同步](protocol.md) |
| 维护服务端 | [宿主实现](backend.md) → [引擎契约](engine-api.md) → [并发](concurrency.md)与[存储](storage.md) |
| 了解麻将术语与玩法 | [术语表](terminology.md) → [日麻](rules/riichi.md)／[乐平](rules/leping.md) |
| 维护玩法 | 对应玩法规则 → 对应引擎契约 → [版本策略](versions.md) → [验收矩阵](testing/matrix.md) |
| 许可与素材 | [第三方许可证与素材来源](../licenses/README.md) |
| 验证与部署 | [开发规范](development.md) → [测试策略](testing.md) → [专项指南](testing/integration.md)／[运行指南](operations.md) |

## 文档职责

| 资料 | 维护内容 | 维护边界 |
| --- | --- | --- |
| [根 README](../README.md) | 项目简介、快速启动和入口 | 不展开能力清单或验收记录 |
| [AGENTS.md](../AGENTS.md) | 开发必须遵守的约束 | 不维护版本号、功能进度和操作手册 |
| [麻将术语](terminology.md) | 统一通用及玩法专用的中文名称 | 具体裁决和分值由玩法规则契约维护 |
| [功能状态](features.md) | 能力的实现状态与边界 | 不把已有代码等同于专项或发布验收通过 |
| [架构](architecture.md) | 三层职责、依赖、装配和主要链路 | 具体字段、规则和参数交给相应契约 |
| 主题契约 | 当前行为、接口、字段、规则、不变量及必要差异说明 | 不堆积每轮开发过程和测试日志 |
| [版本策略](versions.md) | 当前版本表、冻结绑定和升级策略 | 其他文档仅在解释编码或规则差异所必需时引用具体版本 |
| [后续计划](roadmap.md) | 待实现、待验收、暂缓事项及完成条件 | 不重复当前能力清单；完成后移出待办并链接证据 |
| [开发规范](development.md) | 日常工作流程、工具入口和检查要求 | 专项环境与长测步骤放入验证指南 |
| [测试策略](testing.md)及[矩阵](testing/matrix.md) | 测试方法、用例要求和验收目标 | 目标不标为已经执行或通过 |
| [执行记录](testing.md#执行记录) | 按月份保存实际环境、命令、结果和限制 | 保留当次语境，不代替当前功能状态或待办 |

同一事实在上表对应位置维护，其余文档使用链接。源码定义可执行类型及 DDL，契约解释语义与约束；发现不一致时先确认预期，再同步实现、契约及测试，不能仅以改文档掩盖行为问题。

## 主题入口

| 主题 | 文档 |
| --- | --- |
| 客户端 | [交互与运行](client.md)、[HTTP/WS API](api.md)、[通信与同步](protocol.md) |
| 服务端与运行 | [通用宿主](backend.md)、[并发和生命周期](concurrency.md)、[配置与部署](operations.md) |
| 在线业务 | [房间标识](room-identifiers.md)、[投票解散](dissolution.md)、[机器人练习](training.md) |
| 数据 | [存储契约](storage.md)、[数据库关系与字段](database-design.md) |
| 可信执行 | [发牌承诺](fairness.md)、[状态审计](audit.md)、[单局分段审计](audit-segmentation.md)、[版本绑定](versions.md) |
| 麻将通用术语 | [麻将术语](terminology.md)、[通用牌例](tiles.md) |
| 规则引擎层 | [Engine 契约](engine-api.md) |
| 日麻 | [规则预设](rules/riichi.md)、[执行契约](../rules/riichi/engine.md)、[计算契约](../rules/riichi/calculation.md)、[结算展示](settlement.md) |
| 乐平 | [规则预设](rules/leping.md)、[执行契约](../rules/leping/engine.md) |
| 验证 | [策略](testing.md)、[矩阵](testing/matrix.md)、[专项操作](testing/integration.md)、[性能采样](testing/performance.md)、[历史结果入口](testing.md#执行记录) |
