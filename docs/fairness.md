# 发牌承诺与验证材料

发牌承诺及赛后材料验证已实现，日麻与乐平共用。承诺和访问控制由服务端负责，洗牌和取牌由各规则引擎负责，客户端通过授权接口访问材料；不改变玩法裁决。

## 时间与范围

Session 是整场对局（日麻为半庄，乐平为配置的 16／24 局），Hand 是其中一局；验证材料必须等 Session 正常结束后才开放，单局结束、流局、暂停、断线、异常和投票取消均不能提前开放。

每局在引擎收到随机材料之前执行两次独立提交：

1. 后端生成随机种子及独立的 32 字节随机盐，绑定局号等上下文，将承诺和私密材料提交 Store。
2. 只有读取到该已提交准备记录，才调用 Engine.Start 或传入 entropy，让引擎发牌；再原子提交状态、事件、账目与结果。

第一步失败不能调用发牌；第二步失败可重试，但复用已保存的种子、盐和承诺。提交确认丢失时从 Store 重新加载，不重新洗牌。引擎失败暂停该场次，不开放材料。

room.start 表示开场请求已可靠接受；第一步后场次可能短暂为 preparing，没有手牌可见。宿主通常立即执行第二步，若存储失败，调度器重试。随机准备不增加引擎 revision，实际发牌才生成手牌事件和 revision。

摘要随本人快照和对局记录公开，包含准备时的 previous_revision；不包含种子和盐。网络使用完整快照，因此客户端可能同时收到摘要和第一份手牌；当前没有外部时间戳、独立见证或“全员收到摘要后才发牌”的确认屏障。服务端保证的是先持久化承诺再调用发牌。

## 绑定与算法

通用格式和验证函数在 [pkg/fairness](../pkg/fairness/commitment.go)，版本为 `mahjong/deal-commitment/v1.0.0`。

公开上下文包含：

- session_id、hand_id、唯一 request_id、准备时 previous_revision。
- 完整 Binding：规则 ID/版本、配置及摘要、引擎 ID/版本、产物摘要、API 和结构版本。
- 有序稳定席位、初始化参数摘要、冻结的公开策略。

承诺计算为：

```text
payload = {"context":公开上下文, "seed":种子的标准 Base64, "salt":随机盐的标准 Base64}
canonical = engineapi.CanonicalJSON(payload 的 JSON 编码)
hash = SHA256(UTF8("mahjong/deal-commitment/v1.0.0\n") || canonical)
```

hash 为小写十六进制字符串；CanonicalJSON 递归排序对象键、紧凑输出，保留数字精度，具体编码以源码和 golden 测试向量为准。种子长度由请求确定（首局 32 字节，后续请求 1–4096 字节）；盐固定 32 字节，每局独立生成。

首局 hand_id 为 `session_id + "/hand/1"`，通过 StartRequest.HandID 告知引擎；request_id 的 start 值保留给首次开场。下一局由引擎在 EntropyRequest.HandID 中预先声明唯一局号，后端不推断圈数或连庄。消耗对应材料的转移必须输出且只输出一次匹配的 hand_started，否则暂停。所有 hand_started 必须对应承诺，禁止未申请材料就开始新局。

Verify 只检查承诺，不会自动核对完整牌谱。服务端现有[状态审计](audit.md)从绑定的规则／引擎、原始种子及命令重跑，核对实际状态和投影，覆盖牌墙、手牌及弃牌。独立客户端不能只凭一次 Verify 成功就认为完整对局已校验，还需独立保留原承诺／审计锚点并核对相应历史。当前日麻使用 sha256-fy/v1.0.0，算法代码为 rules/riichi/tile.go 的 NewWall。初庄还使用同一首局材料的独立域推导。种子与盐均保存在服务端受限记录，不交给客户端作为局内输入。

## 隐私策略

房间创建命令可指定 verification_policy；默认 participants。该字段随房间公开，参与者可在准备前查看，场次开场时冻结；没有运行中修改接口。

| 策略 | 整场正常结束后的访问者 |
| --- | --- |
| participants | 该场次的参赛用户 |
| public | 任何已认证游戏用户，不包含匿名访问 |
| never | 不提供种子或盐的下载 |

匹配场固定 participants，不接受其他值；好友房可选择三种策略。种子可推导完整牌墙及原本隐藏的手牌，因此 participants 也意味着赛后向参赛者开放这些信息；never 仅禁止下载随机材料，不限制结束或解散后参赛者的明牌回放。

验证材料不会自动放入 WebSocket、快照、对局记录或回放。正常结束后仍需单独调用验证接口。暂停和取消记录始终不开放，不以“单局已结束”或“房间已关闭”替代正常 session_ended。

## 接口与验证

```text
GET /v1/verification/{session_id}
Authorization: Bearer <token>
```

成功返回 session_id、policy、materials 数组，每项包含 commitment（context 和 hash）、seed、salt。尚未结束返回 VERIFICATION_NOT_AVAILABLE；不符合策略返回 FORBIDDEN；无认证返回 UNAUTHENTICATED。返回前重新校验承诺、配置/席位/策略绑定、材料与实际发牌输入、hand_started 的对应关系；损坏记录返回 CORRUPT_STATE。

客户端应在对局期间独立保留快照 `views[].commitments` 中的原始承诺，结束后使用 `fairness.Verify(retainedCommitment, material)` 核对。只下载赛后承诺并与同一响应的材料比对，无法发现服务器同时重写摘要和材料。对局记录中的承诺便于检索，但不能代替对局期间独立保存的值。

本能力验证材料是否与已保存承诺一致；它不证明服务器生成种子前没有挑选结果，不阻止拥有数据库权限的人读取明文材料，也不提供外部签名、时间戳或多方随机贡献。后续若需要这些保证，应单独扩展协议。

## 版本约束与测试

所有场次必须包含有效 verification_policy 和逐局承诺；缺失材料或策略属于 CORRUPT_STATE，不补生成承诺。注册引擎必须声明当前发牌协议，恢复和回放须匹配原场次完整绑定，版本约束见[版本策略](versions.md)。

测试包括：独立计算的 golden 向量、种子/盐/局号/版本/策略篡改、正常和异常结束权限、快照与对局记录不含种子、先提交后调用引擎、准备失败不发牌、应用失败复用材料、多个单局直到整场结束才开放、SQLite 重启恢复、实际日麻首局接入。失败和权限测试不是对服务器恶意控制的证明。

实际执行结果见[发牌承诺历史验证](testing/records/audit-baseline.md#发牌承诺历史验证)，当前待办见[后续计划](roadmap.md)。

乐平引擎采用独立的洗牌／骰子域及牌墙算法，详见[乐平契约](../rules/leping/engine.md)；原发牌承诺协议与审计无需复制。不能用日麻 NewWall 验证乐平牌墙，验证须按冻结的 leping 引擎与原始材料重跑。

## 赛后明牌回放

独立 review 接口只对原场次参与者开放：整场 ended 或 cancelled 后可取得各席位手牌观察，回放权限独立于 verification_policy。进行中、准备和暂停仍仅本人视角，单局结算不等于整场结束。回放不返回种子、盐或完整牌墙，不向实战快照推送其他席位私有状态。随机材料下载继续遵守前述验证策略和正常结束条件；never 仍拒绝材料下载，解散也不开放材料。接口与错误见[API](api.md#分页明牌回放)。
