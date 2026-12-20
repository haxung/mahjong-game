# 规则引擎与后端交互 API

本文定义三层框架中服务端与规则引擎层的边界，已实现为 `engine-api/v1.0.0` Go 契约，日麻和乐平均通过该接口接入通用宿主。共享包固定 `mahjong/pkg/engineapi`，具体类型和签名见 [api.go](../pkg/engineapi/api.go)，当前实现限制及接入要求见 [后端说明](backend.md)。本文为引擎边界和交互契约的权威文档；[日麻规则](rules/riichi.md)和[乐平规则](rules/leping.md)分别定义已有玩法的业务行为。

## 设计目标

切换规则后复用房间、匹配、开场执行、庄位记录、分数记账、结束执行、恢复及回放服务。规则引擎负责玩法裁决及结果，房间、匹配、换位等在线业务由后端决定并可靠保存。

不把日麻阶段机写进通用后端，也不让后端读取引擎内部状态后自行推断连庄或结束。当前采用进程内 Go 接口调用，不引入独立引擎服务；契约使用可序列化值类型，为将来 RPC 保留边界。

## 职责矩阵

| 能力 | 规则引擎决定 | 通用后端执行 |
| --- | --- | --- |
| 房间 | 玩法人数、配置合法性、开场参数要求 | 身份、席位、换位、准备、房主、加入退出、解散投票 |
| 匹配 | 规范化规则配置、匹配兼容键 | 排队、预留、确认、取消、分房及准备阶段自动开场 |
| 开场 | 初始分数、庄位算法、发牌和初始阶段 | 检查全员准备、冻结绑定、提供随机材料、原子保存 |
| 庄位 | 初庄、连庄、轮庄及单局／场次推进 | 记录并广播引擎输出，禁止自行 `dealer+1` |
| 行动 | 合法动作、阶段、响应资格、优先级、超时默认动作 | 鉴权、限流、串行化、截止调度、提交命令 |
| 计分 | 役符番、付款人、金额、供托及最终排名 | 校验账目结构、事务记账、唯一键防重、查询 |
| 结束 | 单局/场次正常结束条件、下一局状态 | 保存结束结果、广播、释放占座和回到等待状态 |
| 人工终止 | 不伪造正常规则结果 | 按房间/运维政策标记取消，保留终止前状态 |
| 回放恢复 | 状态编码、规则事件归约、视图投影 | 存储、读取、排序、版本选择、权限及完整快照恢复 |
| 平台能力 | 无 | 登录 SDK 适配、网络、支付、发行 |

房间物理席位 `seat_id` 在场次内稳定；场风、自风、庄位和行牌顺序由引擎管理。用户与席位映射仅由后端管理，引擎只接收席位，不接收账号和连接。

## 对外接口

以下为语言无关的类型契约；具体 Go 类型已映射到共享契约包，不在文档中保留第二套签名。

| 方法 | 输入 | 输出 |
| --- | --- | --- |
| Describe | 无 | Descriptor |
| Normalize | 原始规则配置 | RuleSpec 或 error |
| Start | StartRequest | Transition 或 error |
| Handle | State、Input | Transition 或 error |
| Observe | State、Viewer | Observation 或 error |
| Encode / Decode | State / StateBlob | StateBlob / State 或 error |
| Reduce | State、已提交 Event | 新 State 或 error |

`Handle` 是唯一常规命令入口。LegalActions、和牌评估、计分、响应裁决、局场推进属于引擎内部能力，后端不能依次调用它们来拼装麻将流程。必要的调试/分析接口单独设计，不进入权威对局写路径。

方法必须无 IO、无隐藏可变全局状态、无墙钟依赖；相同版本和输入产生相同输出。不得修改传入状态。业务拒绝返回错误且无候选变更；panic、损坏状态或不满足契约属于引擎故障，暂停该场次并告警，不自动换引擎继续。

## 公共数据模型

### 引擎描述与绑定

Descriptor：`implementation_id`（不可变实现标识）、`deal_protocol`（新发牌承诺协议为 hand-id/v1.0.0）、`engine_id`、`engine_version`、`artifact_digest`、`api_version`、支持的规则/状态/事件/视图结构版本、配置 schema 和座位数量范围。玩法能力及负载上限尚无独立 Descriptor 字段，当前输入大小限制由宿主校验。规则实现摘要来自冻结源码清单，不使用整个服务二进制；版本注册、严格绑定和开发库边界见 [版本文档](versions.md)。

RuleSpec：`ruleset_id`、`ruleset_version`、`normalized_config`、`config_hash`、`match_key`、`seat_count`、`initialization_schema`。`match_key`必须包含影响共同对局的全部规则差异；后端仍核对完整绑定，不仅信任一个字符串。配置必须为有效 JSON，config_hash 为其精确字节的 SHA-256；建议用 CanonicalJSON 生成稳定规范化编码，日麻默认配置固定为 `{}`。

Binding：完整 Descriptor 与规范化 RuleSpec。创建房间或匹配票据时验证并绑定引擎，开场时将完整 Binding 固定到场次。当前房间规则和场次绑定不可通过命令修改。

StartRequest：`session_id`、`hand_id`、有序稳定席位列表、已冻结 RuleSpec、经引擎校验的 `initialization`、`random_material`。初庄模式等业务参数由引擎 schema 定义，房主不能直接注入任意牌墙；固定牌墙仅由隔离测试入口提供。

State 是引擎专有不可变值，后端不得解析其牌形、振听、场风等字段。StateBlob 包含结构版本、引擎编码的原始字节及其摘要；只在受限存储保存。后端另存连接、成员、时钟和幂等记录，不能混入规则状态。

### 输入

Input：`input_id`、`expected_revision`、`kind`、以及对应的有类型载荷：

| kind | 载荷与含义 |
| --- | --- |
| player_action | seat_id、decision_id、action_id、parameters |
| timeout | decision_id、timer_generation；表示该决策整体截止 |
| continue | continuation_id；结算展示结束等后端屏障已解除 |
| entropy | request_id、random_material；满足引擎此前请求的随机需求 |

客户端不能直接构造引擎 timeout、continue、entropy；`game.continue` 只是确认宿主的结算屏障。后端验证身份到席位映射与时间资格，引擎再验证动作与阶段。客户端不直接传引擎 revision；多人同时响应时，后端基于当前已提交状态构造 expected_revision，避免第一家响应使其他玩家的合法响应失效。

decision_id 在整个场次内唯一；一次响应提交可更新 revision 而不替换仍有效的其他玩家 action_id。规则使某选项失效时必须在后续观察结果中撤回，迟到选择由引擎拒绝。Input 内不含 request_id 身份凭据；外部请求幂等与内部 input_id 映射由后端记录。

### 转移结果

Go 类型 Transition 包含 `BaseRevision`、`NextRevision`、`NextState`、有序 `Events`、`Runtime`、`InitialAccounts`、`LedgerBatches`、`LifecycleChanges`。每次成功转移 revision 加一；只读 Observe 不增加 revision。

- Events：引擎事件，包含事件类型、schema 版本、内容。必须足够让 Reduce 重建 next_state，不允许只有描述文字而缺少恢复信息。
- Runtime：完整替换当前调度计划，而非增量补丁；包括待决策窗口、继续屏障或随机请求。引擎不返回执行 SQL、发网络消息等任意副作用。
- InitialAccounts：开场时声明的初始账户及余额。
- LedgerBatches：标准化账目批次，适用于立直供托、局内即时结算、单局和场次结算，不假定只能局末计分。
- LifecycleChanges：明确的场次/单局开始、单局结束、庄位变化、场次正常结束及标准结果。单局结束不必结束场次，同一转移可含多个有序变化。

后端保存 next_state、events、runtime、账目、生命周期与命令结果于同一提交边界。标准结果必须与 next_state 中引擎的计分及进度状态一致；它们是同一转移的可查询投影，不是两个独立可写来源。

### 决策与调度

Decision：`decision_id`、`actors`、`deadline_class`，不携带玩家动作。ActionOption：`action_id`、命名空间下的 `action_type` 和可选 `parameters`；当前不含独立参数 schema 或通用展示分类字段。例：`riichi.discard`、`riichi.riichi_discard`；后端不按这些字符串分支。

实际动作仅由 Observe 返回给对应玩家，公共 runtime 不暴露其他玩家选项。一个 Decision 可同时等待多人；引擎保存已选响应，后端只提交每次选择和整体 timeout。timeout 由引擎把未响应者转为其规则默认动作并裁决，不要求后端识别吃碰杠和。

deadline_class 对应宿主时限类别，如 turn、response；当前时长见[宿主说明](backend.md#调度与继续)。后端在决策首次提交时计算绝对截止时间并持久化；相同 decision_id 后续变更不延时。timer_generation 拒绝旧定时器；取消的窗口不再触发。时限属于服务策略，超时采取何种合法动作属于引擎策略。

继续屏障包含 continuation_id 和 deadline_class，后端在确认/时限满足后发 continue；当前为所有真人确认或 30 秒截止，机器人不占确认名额。引擎自行判断下一局初庄、点数、牌墙及场次结束。无等待的内部阶段在单次 Handle 中推进至稳定状态；限定步数，避免死循环。

随机请求含唯一 request_id、下一局 hand_id 和所需材料规格。后端使用安全随机源提供一次性种子并受限持久化，引擎用固定版本的无偏算法生成牌墙；重试使用同一材料。每局随机请求独立，不允许新生成随机材料来恢复历史状态。局内不公开种子和随机盐；整场正常结束后由后端按冻结的隐私策略提供验证材料，见 [发牌承诺](fairness.md)。宿主先单独提交承诺再调用 Start/entropy；hand_started 必须匹配已准备的 hand_id。首局 ID 由 StartRequest.HandID 提供，后续由 EntropyRequest.HandID 提供。

### 标准账目及结果

LedgerBatch：`batch_id`、`reason_code`、`unit`、有序 Transfers、可公开的计分明细。Transfer：`from_account`、`to_account`、非负整数 `amount`。账户为稳定席位或场次内规则托管账户，例如供托池；不是现金钱包。

开场余额单独作为初始化声明，不伪造转账。后端检查账户存在、金额范围与溢出、批次唯一及收支守恒，不自行计算役符和是否允许负点。负点政策由规则决定。最终马点等使用独立 result unit/scale 和成绩明细，不混入牌桌转账。

Progress：当前 hand_id、dealer_seat（可空）、round_label、规则扩展信息。Lifecycle.Result 是引擎提供的 JSON 结果，单局与场次结果分别随 hand_ended／session_ended 输出，具体字段由各玩法契约定义。

后端使用生命周期种类、Progress 和原始结果索引、归档，客户端按玩法契约展示。半庄、本场、符、番等放规则扩展视图/明细，不作为通用表强制列。回放与对局记录以已提交结果为准，不按当前规则重新算旧分数。

### 观察结果

Viewer 仅支持 public 或指定 participant seat；由后端鉴权构造。Observation 包含视图 version、public、private（可选）及 actions（可选）；公开结果作为对应玩法 public 的一部分提供。后端在外层补充房间成员、连接状态和实际截止时间。

公共信封稳定，规则内容允许命名空间扩展。后端不可将完整 State 或 events 直接广播；恢复与回放统一调用对应版本 Observe。客户端新增玩法仍需适配其 UI，后端无需实现该玩法的动作语义。

## 提交和恢复流程

```text
已认证请求 → 幂等查询 → 房间串行执行器
  → 校验成员/截止时间 → 引擎 Handle
  → 校验输出结构、revision、账目及生命周期
  → 数据库原子提交 → 发布新内存状态
  → Observe 生成各玩家视图 → 推送
```

当前检查引擎 base_revision 及被修改记录的存储 revision，冲突则拒绝提交；跨节点所有权代次留待多节点方案设计。外部命令提交结果不确定时先按用户和 request_id 查询持久化结果，不重算随机数或重复记账。提交失败不能应用部分庄位、点数或结束状态。后端人工取消使用独立服务事件，保留最后引擎状态；不会调用正常场次结束计算来冒充完赛。

规则事件保存在按 revision 排序的转移历史中；暂停和取消保存在独立 ServiceEvent 列表，记录当时的引擎 revision，不共享一个事件序号。Reduce 仅消费规则事件。计分与生命周期投影用于查询，恢复时不能再次执行这些外部写入。重放验证应检查投影与规则状态一致。

回放模式分为：恢复用 Decode + Reduce；验证用初始请求和已记录 Input 再运行 Start/Handle 并比对摘要。后者已由[状态审计](audit.md)实现，并核对事件、账目、调度及生命周期投影。两者都锁定原始 Binding。客户端回放用重建状态逐步 Observe，复用现有授权和视图序列机制。

存档缺少对应引擎或事件解码器时明确报版本不可用，不以最新规则回放。对局快照、引擎产物和 schema 保留策略必须共同管理。以检查点前缀为空状态执行首个初始化事件，确保不依赖调用 Start 生成新的随机结果。

## 切换规则时的改动范围

新增一个实现本契约的引擎或规则预设、注册描述及 schema、补齐契约测试和玩法测试；客户端按能力适配。房间、匹配执行器、计分账本、回放存储、连接与鉴权不增加玩法分支。

切换只作用于新场次。若新玩法需要本契约未表达的能力，先升级 API 并做兼容设计；不承诺任意游戏无需修改公共契约。不能用任意 JSON 回调或引擎直接写数据库绕过边界。

## 宿主接入校验

以下检查补充前述语义；宿主拒绝不满足契约的描述或转移，不能部分提交。

- Describe 的固定版本及产物摘要不可漂移，API 匹配 engineapi.Version。Normalize 的 SeatCount 为 1–16 且在 Describe 范围内；ConfigHash 匹配规范化 JSON 精确字节摘要。数字保留 json.Number，避免 float64 损失精度。
- 公共开场入口不接受自定义初始化；Start 验证默认 `{}` 或返回 INVALID_CONFIG。首转移 BaseRevision=0、NextRevision=1，且只声明一次 session_started。
- Encode 返回有效 JSON、结构版本及精确内容 SHA-256。StateBlob.Data／Event.Data 为字节，宿主 JSON 中用 base64 保存；Decode 不依赖外部可变状态。Reduce 接受初始化事件前的 nil，归约后编码须与候选状态一致。
- Runtime 完整替换。响应可保留原决策 ID，但关闭的 ID 不可重用，新窗口 ID 在场次内唯一；运行中稳定状态必须等待决策、继续或随机材料，规则结束后不能继续等待。
- 生命周期类别为 session_started、hand_started、dealer_changed、hand_ended、session_ended。庄位变化提供 Progress，结果提供有效 JSON；复合玩法明细由引擎负责。
- 账户及单位在 Start 声明，普通 Handle 不新增账户；所有点数变更均输出账目，不只修改私有状态。公开结果、账本及内部状态的一致性由引擎回归验证。
- 随机请求大小为 1–4096 字节，首次开场材料为 32 字节。Observe 的 Version 匹配 ViewVersion，内容仅对指定席位可见；内部报错或 panic 不通过公开错误泄漏隐藏状态。

## 契约错误与验收

引擎业务错误：INVALID_CONFIG、ILLEGAL_ACTION、STALE_DECISION、INVALID_PARAMETERS；契约错误：REVISION_MISMATCH、UNSUPPORTED_SCHEMA、CORRUPT_STATE、ENGINE_INVARIANT_BROKEN。业务错误可安全映射给本人，内部诊断不包含隐藏信息的公开载荷。

当前编码与范围见本契约，客户端消息限制见[API](api.md)；JSON Schema 自动校验及完整示例 schema 尚待补充，Start/Normalize 必须自行验证规则输入。同一通用宿主已接入日麻与乐平；契约测试另使用确定性的合成测试引擎，后者刻意采用不同初庄、即时计分和结束条件；合成引擎仅验证契约，不宣称新增正式玩法。测试场景见 [测试文档](testing.md)。

## 已接入引擎

| 实现 | 专用契约 |
| --- | --- |
| `rules/riichi` | [日麻规则](rules/riichi.md)、[场次执行](../rules/riichi/engine.md)、[结算展示](settlement.md) |
| `rules/leping` | [乐平规则](rules/leping.md)、[场次执行](../rules/leping/engine.md) |

各自版本由[版本表](versions.md#当前版本)维护，配置及动作参数由专用契约定义。两种玩法均通过本 API 接入宿主，宿主不能通过直接调用纯计算函数自行编排对局。

## 赛后四家视图组合

宿主仅在原场次正常结束或解散、且访问者为原参与者时，按原有 Viewer.SeatID 逐席调用 Observe，组合为独立分页回放响应；不解析或直接暴露 StateBlob，不增加实战 Viewer 的全知标志，不修改引擎绑定。结果移除 actions，不携带 timers；客户端全知显示与玩家视角切换只针对这些已授权数据。具体接口见[API](api.md#分页明牌回放)。

## 宿主审计检查范围

在线快照与普通动作使用[单局分段审计](audit-segmentation.md)，局末、终态、完整审计接口和恢复保留整场核验。该变化仅调整宿主重复检查范围与审计报告，不改变 Engine 的 Start／Handle／Encode／Reduce 契约、规则实现身份或冻结随机材料。
