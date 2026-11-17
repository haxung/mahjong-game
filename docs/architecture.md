# 项目架构

在线麻将框架由客户端、服务端和规则引擎层组成，当前已接入日麻与乐平两种玩法。本文定义三层职责、调用关系和扩展边界；实现状态见[功能状态](features.md)，待办见[后续计划](roadmap.md)，验证结果见[测试记录](testing.md#执行记录)。

## 目标与边界

框架复用在线麻将的交互、房间、匹配、可靠执行、存储、恢复与回放能力，由不同规则引擎提供玩法行为。当前客户端为 React HTML5，服务端为单节点 Go 模块化单体；引擎在服务进程内通过 Go 接口调用，不单独部署。

各玩法接入情况见[功能状态](features.md#玩法接入)，扩展与发布准备见[后续计划](roadmap.md)。

## 三层职责

| 层次 | 负责 | 契约与约束 |
| --- | --- | --- |
| 客户端 | 输入、布局、牌面、声音、合法动作选择、结算与回放展示 | 通过 HTTP / WebSocket 接入；按已声明视图做玩法适配，不自行裁决、扣分或推断未公开状态 |
| 服务端 | 认证与连接、房间和匹配、资格、命令与并发、调度、存储、账本、恢复、审计及访问权限 | 传输层调用通用宿主；宿主只通过 Engine 和 Store 契约调用规则与存储 |
| 规则引擎层 | 配置规范化、合法动作、响应优先级、状态机、计分、结束条件、事件归约、编码与观察 | 使用显式输入；不依赖网络、数据库、平台 SDK、系统时钟或隐式随机数 |

机器人是玩法策略适配：只读取本席 Observation，选择原始合法动作，经服务端提交；它不代替规则引擎裁决，也不取得其他玩家暗手或牌墙。日麻和乐平各有策略，详见[训练说明](training.md)。

## 系统结构

下图表示运行时调用。三层是职责划分；服务端与规则引擎层当前位于同一 Go 进程。部署时由受信代理终止 TLS，本地开发使用 HTTP / WS。

```mermaid
flowchart TB
    subgraph Client[客户端]
        C[React HTML5：交互、牌桌、结算、回放]
    end
    P[受信反向代理：HTTPS / WSS]
    subgraph Process[Go 服务进程]
        subgraph Server[服务端]
            T[传输层：认证、命令、连接与快照]
            H[通用宿主：房间、匹配、调度、恢复与审计]
            S[Store 适配器]
            T --> H
            H -->|storage.Store| S
        end
        subgraph Engines[规则引擎层]
            R[日麻 rules/riichi]
            L[乐平 rules/leping]
        end
        H -->|engineapi.Engine| R
        H -->|engineapi.Engine| L
    end
    C --> P
    P -->|HTTP / WS| T
    S --> D[(SQLite / PostgreSQL)]
```

SQLite 为默认存储；PostgreSQL 适配已有实现，真实服务验收仍待完成；开发内存适配器不连接数据库。开发身份与令牌位于传输层内存，重启后重新登录。

## 源码与职责

| 路径 | 当前职责 | 说明 |
| --- | --- | --- |
| `web/` | React 客户端及两种玩法的展示适配 | [客户端](client.md)、[API](api.md) |
| `cmd/server` | 读取配置、注册引擎与机器人策略、装配存储／日志／指标、恢复、启动与关闭 | [运行指南](operations.md) |
| `internal/transport` | 开发认证、HTTP/WS、严格解码、连接替换与可见快照推送 | [通信协议](protocol.md) |
| `internal/backend` | 房间、匹配、资格、通用引擎宿主、账本、调度、回放和审计 | [后端实现](backend.md) |
| `internal/storage` 及其适配器 | Read／Commit 契约、业务根 CAS、定向查询、关系表和证据追加 | [存储](storage.md)、[数据库设计](database-design.md) |
| `pkg/engineapi` | 宿主与规则引擎共享的版本化接口和数据类型 | [引擎 API](engine-api.md) |
| `rules/riichi` | 日麻规则计算、场次执行、归约及观察 | [规则](rules/riichi.md)、[引擎契约](../rules/riichi/engine.md) |
| `rules/leping` | 乐平规则计算、场次执行、归约及观察 | [规则](rules/leping.md)、[引擎契约](../rules/leping/engine.md) |
| `rules/tiles` | 通用牌集、实体编号和牌例记法 | [牌例记法](tiles.md) |
| `internal/bot/{riichi,leping}` | 各玩法的合法动作选择策略 | [训练说明](training.md) |
| `pkg/fairness` | 发牌承诺上下文、摘要计算和验证 | [发牌验证](fairness.md) |
| `internal/observability` | 结构化日志、指标及 HTTP 包装 | [运行指南](operations.md) |
| `internal/testengine` | 仅用于验证通用契约的合成引擎 | 不注册为正式玩法 |
| `cmd/rulemanifest` | 规则实现源码摘要的生成与检查 | [版本策略](versions.md) |

房间、大厅、匹配和历史记录是宿主内部职责，当前不是独立服务。根 Makefile 为工具入口，Go 工具依赖单独固定，见[开发规范](development.md)。

## 包依赖与装配

客户端只依赖服务端协议，不导入 Go 内核。服务进程的源码依赖如下，箭头表示导入关系：

```mermaid
flowchart TD
    Main[cmd/server] --> T[internal/transport]
    Main --> H[internal/backend]
    Main --> R[rules/riichi 与 rules/leping]
    Main --> B[internal/bot 各玩法策略]
    Main --> Adapters[internal/storage 各适配器]
    T --> H
    H --> API[pkg/engineapi]
    H --> Store[internal/storage 契约]
    H --> Fair[pkg/fairness]
    Fair --> API
    Adapters --> Store
    R --> API
    R --> Tiles[rules/tiles]
    B --> API
```

装配入口创建具体引擎和策略并注入宿主。宿主按场次冻结绑定选择引擎，业务代码不得按动作名、役种或玩法 ID 分支；客户端及策略可按各自契约适配玩法。数据库驱动留在存储适配器中，不进入宿主或规则内核。

## 操作处理链路

1. 客户端从本人快照读取服务端合法选项，提交原始动作 ID 和参数，不指定他人身份或席位。
2. 传输层校验认证、协议和命令信封；宿主取得对应业务锁，检查幂等结果、房间、场次、窗口、期限和资格，并按审计契约检查状态。
3. 宿主构造通用 Input，调用场次绑定的 Engine.Handle；引擎返回候选状态、事件、账目、生命周期和调度要求。
4. 宿主校验转移及投影，通过 Store.Commit 原子提交状态、证据、账目和请求结果。冲突或失败不部分确认；确认丢失先查询原请求结果。
5. 服务端调用 Engine.Observe 生成本人可见快照，客户端据此更新显示；规则内部状态和未公开信息不进入玩家消息。

发牌使用先提交承诺、再消耗随机材料的流程。超时、继续和后续随机材料输入同样经过房间串行及持久化边界。客户端倒计时只作展示，实际截止由服务端判定。详细契约见[引擎 API](engine-api.md)、[并发](concurrency.md)和[发牌验证](fairness.md)。

## 业务模型

- Room：组织玩家和席位的房间，可承载多个场次；短号与永久 ID 见[标识说明](room-identifiers.md)。
- Session：冻结规则配置、引擎绑定和参与席位的一场对局；日麻为半庄，乐平为配置的 16／24 局。
- Hand：场次内的一局，规则相关进度由引擎输出；不将日麻的场风、本场或供托强加给其他玩法。
- ActionWindow：引擎定义合法响应及裁决，宿主负责期限和输入执行。
- RuleSnapshot／Binding：冻结的玩法配置和完整引擎身份，默认版本更新不改变已有场次。

牌、手牌、副露和牌河的玩法含义由引擎维护；通用实体编号与记法由 `rules/tiles` 提供。弃牌历史与实体当前位置分开记录，被鸣走的牌不重复计入实体数量。

## 在线执行与存储

宿主管理运行、决策、继续、随机材料、结束和取消等通用生命周期；摸打、鸣牌、抢杠、连庄和计分由引擎决定。结算继续屏障由服务端按真人确认或截止推进，机器人视为就绪。

用户、房间和匹配池按业务键串行；全局索引锁不跨数据库或引擎调用。跨聚合一致性使用事务和版本检查。好友房、精确匹配、投票解散及离线策略见[后端说明](backend.md)和[解散契约](dissolution.md)。

存储通过 Read／Commit 契约定向读取、更新业务根并追加证据，当前状态、历史、材料、账目与审计段分表。数据库是确认成功的依据；结构和字段由[数据库设计](database-design.md)统一维护。

## 恢复、回放与审计

恢复使用已绑定引擎验证活动场次并继续最新已提交状态及原截止时间，不生成替代历史的随机材料。回放按局读取并归约历史事件；整场结束或解散后，明牌回放在服务端验证原参与者身份后组合各席位观察；随机材料下载权限单独控制。

在线审计复用已验证前缀检查当前段，主动完整审计和恢复遵守完整证据验证策略。可选数据库外 HMAC 密钥用于签名检查点及快速恢复；检查范围、可信边界与失败处理由[审计契约](audit.md)和[分段方案](audit-segmentation.md)定义。

## 新增玩法与发布边界

新增玩法实现 Engine 契约，补齐版本化规则、编码、归约、观察和测试；装配入口注册对应实现，客户端适配展示，必要时提供机器人策略。房间、匹配、账本、存储、恢复及审计继续使用通用流程。已有日麻与乐平接入体现这一边界，不要求将引擎拆成网络服务。

开发期每种玩法仅保留当前版本，不自动删除实际开发库。上线前需要明确生产身份、容量、安全运维及历史保留策略；实现能力、测试覆盖和发布验收分别记录，见[后续计划](roadmap.md)与[版本策略](versions.md)。
