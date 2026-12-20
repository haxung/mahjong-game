# 数据库设计与字段说明

本文定义服务端当前存储的表关系、字段和事务边界。房间、场次、账目、证据及审计数据由通用宿主管理，玩法内部状态由引擎编码，不按日麻／乐平分别建表。读写契约及适配器见[存储说明](storage.md)，执行结果见[测试记录](testing/records/2026-11.md)。

## 目标与取舍

保留单节点、SQLite 默认和 PostgreSQL 可选的部署方式。将可查询的业务元数据关系化，将持续增长的历史改为追加写入；规则内部状态仍由引擎编码。扩展边界见[后续计划](roadmap.md)。

| 设计目标 | 实现 | 边界 |
| --- | --- | --- |
| 定向读取 | 按用户、房间、匹配池、场次及截止时间查询 | 普通命令不读取其他房间的历史；查询计划和容量需真实环境验证 |
| 控制历史写入成本 | 当前状态覆盖，提交、服务事件和发牌材料追加 | 引擎事件仍可能含完整规则状态 |
| 目录与调度检索 | 成员索引、场次摘要、单局目录及截止索引 | 目录查询不加载规则状态 |
| 唯一资格与结算防重 | 主键、唯一约束、外键和事务版本检查 | 宿主仍须校验跨行规则和引擎不变量 |
| 业务与规则分离 | 检索字段独立列，规则载荷保留为 JSON／二进制 | 不按玩法复制业务表 |

不按每张手牌、弃牌、副露和规则动作建立业务表，不按玩法复制整套数据库。房间控制元数据、运行时窗口和计时器等有界对象保留 JSON；席位、转账、提交历史等需要独立查询、唯一约束或追加写入的数据拆表。

## 表结构与关系

共 21 张表。运行时 SQL 完整定义列、主键、外键、约束和索引：

- [SQLite DDL](../internal/storage/sqlstore/schema.sqlite.sql)
- [PostgreSQL DDL](../internal/storage/sqlstore/schema.postgres.sql)

SQL 由适配器嵌入，在空库初始化事务中执行；不是旧库迁移脚本。SQLite 每个运行时连接都须启用外键检查；PostgreSQL 的循环外键在建表后补充。主键使用 `TEXT`，保留现有字符串 ID 与席位契约；不引入平台账号外键。

```mermaid
erDiagram
    rooms ||--o{ room_members : contains
    rooms ||--o{ sessions : hosts
    rooms ||--o| room_codes : reserves
    rooms ||--o{ user_claims : occupies
    match_pools ||--o{ match_tickets : queues
    match_pools ||--o{ match_reservations : reserves
    match_reservations o|--o{ match_tickets : groups
    match_tickets o|--o| user_claims : occupies
    sessions ||--|{ session_members : freezes
    sessions ||--|| session_states : holds
    sessions ||--o{ session_commits : appends
    sessions ||--o{ session_service_events : appends
    sessions ||--o{ deal_materials : commits
    sessions ||--o{ session_accounts : balances
    session_commits ||--o{ ledger_batches : produces
    ledger_batches ||--o{ ledger_transfers : contains
    sessions ||--o{ session_hands : indexes
    sessions ||--o{ session_audit_segments : seals
```

图中为逻辑关系：场次创建事务结束后必须有成员和状态；外键本身不保证父行至少有一个子行。`command_receipts` 按用户／请求定位，`room_code_pools` 保存发号进度，`schema_meta` 保存库结构版本，不依赖当前房间存活。

### 类型与通用约定

- `TEXT` 保存标识、摘要或 JSON 文本；`*_json` 是单个合法 JSON 值，宿主按明确类型校验。数据库不解析规则 JSON。`BLOB`／`BYTEA` 直接保存原始载荷；载荷内部 `[]byte` 的既有 JSON 编码保持不变。
- 时间列统一为 UTC Unix 纳秒 `BIGINT`，由宿主显式提供；`NULL` 表示未发生或不存在。引擎载荷内的时间格式不随数据库列变化。
- `revision` 是可变业务聚合的持久化 CAS 版本，从 1 开始；`head_step` 是原 `Session.Revision`，从 0 开始，每次接受引擎转移加 1。两者不能混用。
- 布尔列采用 `SMALLINT CHECK (... IN (0,1))`，便于两个适配器保持同一契约。金额使用有符号 64 位整数，单位由引擎账目声明，不使用浮点数。
- SQL 中未标 `NOT NULL` 的列可为空；无隐式时间或业务默认值。JSON 中必要字段、摘要格式、ID 非空和数字短号字符检查由宿主补充，不能认为 SQL 已覆盖全部业务约束。

### 结构版本

`schema_meta` 只有一行：`id=1` 为固定主键，`version` 为非空 TEXT 结构版本。新库建表与插入版本行在同一初始化事务完成；启动时只接受服务支持的当前版本，拒绝未标记的非空库或不匹配版本，不自动迁移或清库。当前标记见[版本表](versions.md#当前版本)；DDL 定义表，适配器在同一事务插入版本行。

### 房间与资格

| 表 | 字段 | 含义与约束 |
| --- | --- | --- |
| `rooms` | `id`、`revision` | 永久 UUIDv7 房间 ID；房间及其成员、控制状态统一 CAS |
| | `host_user_id`、`kind`、`status` | 房主；friend／match；waiting／running／closed |
| | `current_session_id` | 当前完整场次，可空；外键到 sessions，提交前宿主检查该场次属于本房间 |
| | `binding_json`、`verification_policy` | 当前房间规则绑定；participants／public／never 验证材料公开策略 |
| | `control_json` | continuation、presence_since、dissolution、votes、seat_swap（[等待换位申请](api.md#等待阶段换位)）；成员及 join_code 分别由关系表读取 |
| | `created_at`、`updated_at` | 创建及最近一次房间聚合修改时间 |
| | `continuation_deadline` | 可索引的结算确认截止，与 control_json 中原期限一致；无屏障时为空 |
| `room_members` | `room_id`、`user_id` | 复合主键；当前房间成员 |
| | `position`、`seat_id` | 房间成员列表位置及物理席位，各自在房间内唯一；换位只改变相关成员的 seat_id 和 ready，不改成员列表顺序 |
| | `display_name`、`bot_strategy`、`ready` | 创建时显示名、机器人策略 ID、准备状态；真人策略为空 |
| `user_claims` | `user_id`、`revision` | 用户唯一资格及 CAS 版本；释放后保留空资格行并递增版本，避免删除重建的 ABA |
| | `room_id`、`ticket_id` | 至多一个非空；分别引用当前房间或匹配票据；均空表示空闲 |
| `room_codes` | `code`、`revision` | 保留前导零的 5～8 位数字串及 CAS 版本 |
| | `room_id` | 独占绑定；每个房间最多一个短号；匹配房不能绑定短号，由宿主校验 |
| | `released_at`、`reusable_at` | 绑定时均空；释放时均非空且后者晚于前者。冷却到期后才可重新绑定 |
| `room_code_pools` | `code_length`、`revision` | 每种号码长度一行，版本化更新 |
| | `next_index`、`permutation_offset`、`permutation_step` | 原 next／offset／step；宿主校验范围和步长与号码空间互质，先发完新号再复用 |

房间关闭后保留小型 `rooms` 行，将状态设为 closed，清除当前成员、当前场次指针和占座资格，释放短号；历史场次继续通过 room_id 引用该房间。关闭和删除不是同一操作，不对历史场次设置级联删除。

### 匹配

| 表 | 字段 | 含义与约束 |
| --- | --- | --- |
| `match_pools` | `id`、`revision`、`binding_json` | 完整规范化 Binding 的摘要作为池 ID；即使池变空也保留版本行，防止队列 CAS 版本复用 |
| | `seat_count` | 由池绑定确定的成员数，用于调度筛选，不改变规则人数 |
| `match_reservations` | `id`、`pool_id`、`revision`、`deadline` | 一次确认预留、所属池、CAS 版本及确认截止 |
| `match_tickets` | `id`、`user_id`、`pool_id`、`revision` | 票据 ID、唯一排队用户、所属池及 CAS 版本 |
| | `entered_at` | 原始入队时间，预留失败返回队列时不重置；同时间按 user_id 排序以稳定选人 |
| | `reservation_id`、`reservation_position` | 可空的确认预留及其中的位置，二者同时存在；保留原 Reservation.Users 顺序 |
| | `confirmed` | 是否已确认；无预留时必须为 0 |

预留人数及票据归属必须满足池中绑定，SQL 外键不会验证 `ticket.pool_id == reservation.pool_id`。队列查询、预留／释放／分房均要求校验并递增 `match_pools.revision`，不能只 CAS 选中的票据而忽略并发入队及选择条件。分房事务先转移 claims 至新建等待房间，再删除票据；预留清理在票据解绑后进行。匹配房全员准备时另行创建场次。

### 场次元数据与当前状态

| 表 | 字段 | 含义与约束 |
| --- | --- | --- |
| `sessions` | `id`、`room_id`、`revision` | 场次 UUIDv7、所属房间、场次聚合 CAS 版本 |
| | `binding_json`、`start_json` | 完整冻结 Binding 和原始 StartRequest；创建后不可修改。start 含随机材料，属于受限数据 |
| | `verification_policy` | 创建时冻结的材料公开策略 |
| | `status` | preparing／running／paused／ended／cancelled |
| | `head_step`、`service_seq` | 已提交引擎转移数、已提交服务事件序号；分别从 0 开始 |
| | `audit_record_digest` | 当前完整审计链摘要；初始无有效审计链时可空。须由现行审计算法计算，不能只哈希数据库行 |
| | `result_json` | 正常终局结果，可空；取消不伪造正常终局 |
| | `created_at`、`ended_at` | 创建时间和终态时间；ended／cancelled 才设置 ended_at，paused 不是终态 |
| `session_members` | `session_id`、`user_id`、`position`、`seat_id` | 开场按席位顺序冻结的成员及位置，与引擎 StartRequest.Seats 一致；成员、席位、位置分别在场次内唯一 |
| | `display_name`、`bot_strategy`、`ready` | 冻结的名称、策略及原始准备状态；保留成员载荷以核对原证据，不随房间下一场成员变化 |
| `session_states` | `session_id`、`head_step` | 每场一行当前状态；step 必须与 sessions.head_step 一致 |
| | `state_version`、`state_data`、`state_digest` | StateBlob 的版本、原始数据和摘要；尚未执行 Start 时可全部为空 |
| | `runtime_json`、`timers_json`、`progress_json` | 当前 Runtime、宿主 Timer 列表及局进度；保留决策窗口 ID、代次和原截止 |
| | `pending_hand_id` | 已保存承诺但尚未提交发牌结果的局号，对应原 pending_deal |
| | `next_wakeup_at` | 可索引的下一次引擎宿主调度时刻；待消费随机材料记为当前可执行时间；暂停／终态为空 |
| | `entropy_pending` | 已准备的首次发牌或当前运行状态存在待消费随机请求；用于索引筛选，即使系统时钟回拨也不能遗漏 |
| | `checkpoint_json` | 可选的现行 HMAC 检查点；密钥不进入数据库 |

当前状态是可覆盖的投影，绑定、输入及追加历史是恢复验证依据。场次的 status、head_step、result、账户等投影必须在同一事务更新，不允许查询到新状态配旧余额。在线存在性仍留在内存，房间离线清理按活动房间批量检查，不把 next_wakeup_at 当作所有宿主定时任务的唯一来源。

### 追加历史与发牌材料

| 表 | 字段 | 含义与约束 |
| --- | --- | --- |
| `session_commits` | `session_id`、`step` | 复合主键，step 从 1 连续追加；对应原 history[step-1] |
| | `input_id` | 首次 Start 为空；其余接受输入在场次内唯一。拒绝的请求不生成引擎提交 |
| | `commit_data` | 原 Commit 的完整有序编码：initial_accounts、input、events、runtime、timers、ledger、lifecycle、digest；不拆散或重新排序事件数组 |
| | `state_digest` | 该转移后的 StateBlob 摘要，必须与 commit_data.digest 一致 |
| `session_service_events` | `session_id`、`seq` | 复合主键，独立连续序号，支持同一引擎 step 上多个暂停／取消事件 |
| | `at_step`、`kind`、`event_data` | 原 ServiceEvent.revision、类型及完整事件，保留 reason 和 dissolution 证明 |
| `deal_materials` | `session_id`、`hand_id`、`request_id` | 每局材料唯一，随机请求在场次内唯一 |
| | `previous_step`、`material_data` | 承诺前引擎 revision；完整 Material，含 commitment.context/hash、seed、salt；追加后不可改写 |

不单独拆一张通用 engine_events 表：当前消费单位是一次完整引擎转移，数组内顺序就是事件顺序。回放按 step 范围读取，减少细粒度连接和重组风险。当前引擎事件体可能包含完整状态，单场总历史仍会增长；进一步改变事件编码属于独立规则实现变更。

发牌必须保持两次提交：先写 deal_materials 和 pending_hand_id，成功后才调用引擎消耗随机材料；随后追加 commit 并清除 pending_hand_id。承诺保存后的崩溃恢复只能使用原材料，不能重抽种子。终局查询和数据库导出仍须遵守原材料权限，不能将这些表作为客户端可直接访问的数据源。

### 账目、单局目录与幂等结果

| 表 | 字段 | 含义与约束 |
| --- | --- | --- |
| `session_accounts` | `session_id`、`account_id`、`unit` | 场次内账户及计分单位；包含供托等系统账户，不只包含玩家 |
| | `initial_balance`、`balance` | 初始余额与当前投影余额；允许负数，是否结束由规则决定 |
| `ledger_batches` | `session_id`、`batch_id` | 场次内唯一账目批次，替代 batches 防重集合 |
| | `step`、`batch_position` | 所属提交及该提交内的批次顺序 |
| | `reason_code`、`unit`、`details_json` | 原批次的原因、单位和可选核算明细 |
| `ledger_transfers` | `session_id`、`batch_id`、`position` | 批次内按原始顺序保存每笔转账 |
| | `from_account_id`、`to_account_id`、`amount` | 两个现存且不同的账户；金额非负。单位相同、整数溢出和余额守恒由宿主验证 |
| `command_receipts` | `user_id`、`request_id` | 复合主键，替代拼接字符串键；不依赖房间是否仍存在 |
| | `request_hash`、`response_json`、`created_at` | 原规范化请求对象摘要、完整 Response 和首次保存时间；相同 ID 不同摘要返回 REQUEST_CONFLICT |
| `session_hands` | `session_id`、`hand_id`、`hand_number` | 单局目录；按生命周期得到的展示序号从 1 开始，不解释具体玩法局数规则 |
| | `start_step`、`end_step` | 本局首个与最后一个引擎提交，均为包含边界；未结束时 end_step 为空 |
| | `progress_json`、`result_json`、`changes_json` | 原始 Progress、单局结果及账户变化投影；由生命周期和账目生成，不重新判型计分 |

Commit 内账目是原始证据，账目表是可核对的查询投影，不是第二套裁决源。初始账户、账目批次、逐笔转账和当前余额必须与提交同时保存；投影重建只按原始记录重放，不修改原证据。单局目录同样可重建，但正常命令同步更新，不引入异步最终一致性。

去重集合 seen_decisions、seen_continue、seen_entropy 不写入当前状态：恢复时从原提交重建，在线作为已验证的场次内缓存；随机请求另有 deal_materials 唯一约束。缓存丢失不能改变拒绝重复窗口／材料的行为。版本校验、单房间串行及 sessions CAS 仍是写入前置条件。

### 单局审计分段投影

分段策略及当前宿主实现范围见[单局分段审计](audit-segmentation.md)。`session_audit_segments` 只保存完整验证并封存的局段，当前未结束段不提前写入；与局末 commit、账户和单局目录在同一事务提交。

| 字段 | 含义与约束 |
| --- | --- |
| `session_id`、`segment_number` | 场次内分段序号，1 起始、连续递增；复合主键 |
| `hand_id` | 该段包含的已结束单局，场次内唯一 |
| `from_step`、`hand_start_step`、`to_step` | 均为包含边界的全局转移编号；from 是上段结束+1，首段为 1，局间转移归入下一段；hand_start 是本局实际开始，to 是局结束。不能拆开一条 Commit |
| `previous_digest` | from_step-1 的 当前锚点，首段为场次根摘要 |
| `record_digest`、`state_digest` | to_step 的 当前记录链摘要及状态摘要；必须与原 Commit 和现行链算法一致 |

连续性、hand_id 与生命周期、链锚点的对应关系由宿主验证。record_digest 绑定 Commit 和发牌材料，不单独绑定服务事件；服务事件仍须按现行头部校验与可选 HMAC 检查点核验，不能用分段摘要替代。表内容可由完整验证过的原始历史重建，不含 HMAC、状态快照或密钥，不可仅凭此表跳过冷审计或旧段原始字节检查。取消中的半局不伪造已结束段，终态完整审计覆盖它及最后一局后的尾部转移。

## 索引与读取路径

| 操作 | 查询方式 | 不应读取的数据 |
| --- | --- | --- |
| 本人快照 | user_claims 定位房间，rooms／room_members 读取元数据，当前 session_states 和账户读取投影；按下节要求验证当前场次历史 | 其他房间历史 |
| 房间命令 | 主键查询房间、当前场次头及最新状态，独立查询用户／请求 receipt；执行前验证当前场次 | 全库 Snapshot、其他场次 JSON 解码 |
| 匹配 | 按 pool_id、entered_at、user_id 选取至多 256 张未预留票据；reservation 索引取确认成员 | 场次历史 |
| 截止调度 | session_states(next_wakeup_at, session_id)、match_reservations(deadline, id) 范围查询；执行前重读并校验 | 已结束场次及全部票据 |
| 对局记录列表 | session_members(user_id, session_id) 关联 sessions 摘要，按 session_id 稳定游标分页；宿主随后逐场完整审计本人记录 | 摘要查询不读 state_data、start_json、随机材料或 commit_data；完整审计会读所选场次 |
| 单局目录 | session_hands 的场次与 hand_number 索引 | 整场规则归约 |
| 回放／回放 | 授权后按场次及 step 范围读取 commits，首期从所需的原始前缀归约 | 其他场次历史；不能因分页跳过必要的前缀验证 |
| 恢复／审计 | 小型业务元数据和按 ID 每批 256 场加载的状态、材料及有序历史 | 一次性把所有场次大载荷放入内存 |

DDL 中的唯一 `(session_id, hand_number)` 同时支持单局目录排序。对局记录关联可能仍需排序，现阶段不复制 created_at 到成员表；在真实数据量上检查查询计划后再决定是否增加物化用户对局记录表。数据库 step 为 1 起始的引擎提交编号，对外回放的 0 起始帧及单局局部编号由宿主显式转换，保持现有协议不变。首期不保存每帧快照或周期回放锚点，深分页仍可能需要归约较长前缀，不能承诺 O(页大小) 回放成本。

### 审计对读取成本的约束

现行威胁模型包含数据库历史被直接改写。只读取当前状态、head_step 和数据库中保存的历史摘要，无法发现“旧载荷被改写但摘要列未更新”的攻击；SQL 表被约定为只追加，也不等于外部写入者无法修改它。因此本方案不承诺热快照和命令审计完全不读历史。

采用[单局分段策略](audit-segmentation.md)：在线重复检查当前段和当前投影，已验证旧段允许延迟到下一局末、主动完整审计、历史读取或恢复时核验。数据库中的分段摘要不能单独建立可信边界；边界必须来自当前进程已验证缓存，冷恢复仍读取完整历史并重跑或验证 HMAC 加完整链。

`HistoryFrom` 限定可信边界后的提交后缀，完整检查入口重新读取旧段；查询范围和读一致性由[存储契约](storage.md#读取与提交)统一定义。缓存、内存及审计复杂度边界见[分段审计](audit-segmentation.md#可信缓存与边界)。

## 事务与并发契约

宿主继续按用户、房间和匹配池加锁，不引入跨引擎调用的全局锁。数据库写事务只接收已计算和验证的候选变更；引擎执行、完整重跑审计、网络调用及等待不放在写事务内。

1. 在一致读事务中读取所需聚合及版本；释放数据库事务后运行引擎并校验候选结果。
2. 写事务先按固定顺序 CAS 聚合根：用户资格按 user_id、匹配池按 id、房间按 id、场次按 id；同类对象按 ID 排序。票据／预留的独立版本按同一稳定约定校验。
3. `UPDATE ... SET revision = revision + 1 WHERE id = ? AND revision = ?` 必须命中一行；新增根以唯一主键插入。子表的变更必须伴随所属根 CAS，不能单独写入。
4. 保存候选最新状态，追加引擎提交／服务事件，更新材料、账目、单局目录及资格，最后写入 receipt；任何冲突或约束失败整笔回滚。
5. 事务成功后提升内存审计锚点并返回成功。提交确认丢失时先查 receipt，不能盲目重跑动作。后台输入没有用户 receipt，须用场次 CAS、input_id 及原调度窗口去重。

| 场景 | 同一事务中的主要变更 |
| --- | --- |
| 创建／加入好友房 | 用户 claim、room／members、短号及发号池（创建时）、receipt |
| 预留／确认／分房 | 池版本、票据／预留、相关 claims、新房间／成员、receipt（用户命令） |
| 接受引擎动作 | sessions／states、一个新 commit、账户与账目、局目录、必要的房间控制状态、receipt |
| 暂停／取消 | session 版本与状态、服务事件及审计摘要、必要的房间控制状态；取消时关闭房间、释放 claims／短号 |
| 最终结算确认 | 房间 CAS、清除 continuation、准备状态与必要的场次关联、receipt；不重写历史结算 |

`rooms.current_session_id` 使用延迟外键以支持同一事务创建场次并更新房间指针。房间绑定不能据此覆盖场次冻结绑定。应用负责“claims 与成员／票据双向一致”“当前指针属于本房间”“step 连续”“状态与账目投影一致”等跨表约束；每项都要有失败回滚测试。

追加记录不提供更新／删除业务 API。没有数据库超级用户防篡改承诺；完整审计仍依据冻结绑定、原始 Start／输入和 当前链核对。HMAC 继续保留数据库外密钥及原防回滚边界，多表和新索引不能替代证据验证。

## 存储接口

公共类型与查询／提交结构见 [store.go](../internal/storage/store.go)，读取范围、返回值所有权、分页与错误语义见[存储契约](storage.md#读取与提交)。三个适配器共享该契约，SQL 适配器按本页表关系和事务顺序执行。

存储类型不能反向依赖宿主 Room／Session 或暴露数据库驱动、SQL 回调与引擎对象；业务层不按数据库类型分支。

## 验收要求

验收覆盖三个适配器的定向读取、证据追加、分批调度与恢复。实际结果见[执行记录](testing.md#执行记录)。

以下为验收矩阵，具体哪些已执行见测试记录；不能将代码接入等同于所有验收完成。

| 验收项 | 必须验证的结果 |
| --- | --- |
| 表约束与跨聚合事务 | 双重占座、重复短号、重复结算、重复请求拒绝；任意中途失败不留下半笔数据 |
| 并发／ABA | 独立房间并行；同房间、池和资格冲突只提交一次；空闲 claim／空池版本不能复用；SQLite busy 与 PG 死锁等可识别重试 |
| 提交确认丢失 | 事务已提交但返回失败时，重试原请求取得原结果，不重复记账或追加历史 |
| 发牌恢复 | 承诺前后、发牌提交前后的崩溃均不改变原材料，恢复保持原决策截止 |
| 审计与历史 | 删除／交换／改写提交、服务事件或材料，伪造账目／状态投影和错误 HMAC 均拒绝；拒绝时不改写原证据 |
| 历史授权 | 对局记录只列本人场次；玩家视角与明牌回放不越权，活动场次不暴露私有材料 |
| 查询与分页 | 普通房间读不访问其他场次大载荷；排序稳定，无 offset 全历史扫描；单局目录与真实生命周期一致 |
| 性能与容量 | 相同确定性日麻／乐平输入对比旧基准，分别测冷审计、热快照、动作写入、调度与回放；记录行数、读取字节、延迟、分配及 SQLite WAL 增长 |
| 两种数据库 | SQLite 文件重开、外键、事务／竞态回归；真实 PostgreSQL 相同契约、隔离级别与索引查询计划验证 |

未执行项继续保留为验收目标，不列为已通过。服务只保留新存储路径。上线前另行确定记录保留、清理和备份策略；本方案不自动删除历史对局、receipt 或账目。

## 设计依据

现行 [宿主模型](../internal/backend/model.go)、[记录编解码与提交](../internal/backend/persistence.go)、[公共引擎类型](../pkg/engineapi/api.go)和两种数据库适配器是本方案的代码依据。并发与证据边界分别沿用[并发约定](concurrency.md)、[状态审计](audit.md)及[发牌承诺](fairness.md)。读写与审计边界须与这些文档保持一致。
