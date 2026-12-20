# 客户端—服务端 API

仓库内 React 客户端的启动、实现范围及验证入口见[客户端说明](client.md)。

本文定义客户端与服务端的当前通信协议，玩法与视图版本见[版本说明](versions.md)。采用 HTTP JSON + WebSocket 完整快照。基地址以下以 `http://127.0.0.1:8080` 为例；部署与同源代理见[运行指南](operations.md)。尚无生产身份接口、增量补发或实战旁观；赛后明牌回放通过独立授权接口提供。

## 认证与 HTTP 路由

先 `POST /v1/dev/login`，body 为 `{"user":"alice"}`。仅开发配置启用时存在，返回 `{"token":"…","expires_at":"…","user":"alice"}`，token 为 12 小时的内存令牌，服务重启失效。用户名非空、至多 64 字节且不含 NUL；此接口没有密码，不用于公网账号。

除健康检查、开发登录及内部指标外，HTTP 加 `Authorization: Bearer <token>`。JSON 请求正文上限 64 KiB，拒绝未知信封字段及尾随 JSON。身份和席位由服务端确定，不发送 user_id 或 seat_id。

| 方法与路径 | 请求／返回 |
| --- | --- |
| GET /healthz | `{"status":"ok"}`，仅存活检查 |
| GET /metrics | 运维 Prometheus 文本，客户端不调用；Compose 对外禁用 |
| POST /v1/dev/login | 上述开发登录 |
| GET /v1/engines | Descriptor 数组（非统一命令信封） |
| POST /v1/rooms/resolve | 短号 → 房间预览，见[加入确认](#房间短号与加入确认) |
| POST /v1/commands | 下文 Request → Response |
| POST /v1/presence | 无需正文 → `{"online":true}`；HTTP 客户端每 30s 刷新 |
| GET /v1/snapshot | Snapshot 对象 |
| GET /v1/records | Record 数组，限本人参与的场次 |
| GET /v1/review/{session}/hands | 参赛者单局目录、边界和结算摘要 |
| GET /v1/review/{session}?hand_id=…&mode=all&from=0&limit=32 | 单局分页回放；all 为赛后四家视图，self 为本人视图 |
| GET /v1/replay/{session}/{step} | View；step 为 0 到 records.steps-1 的整数 |
| GET /v1/audit/{session} | AuditReport；可同时传 `?revision=N&record_digest=HEX` 复核锚点 |
| GET /v1/verification/{session} | 按冻结策略返回正常结束场次的验证材料 |
| GET /v1/ws | WebSocket 升级，首帧认证 |

时间为 RFC3339 字符串，截止判断以服务端为准，时限类别和当前默认值见[宿主时限](backend.md#调度与继续)；所有 ID 均视为不透明字符串，席位为 `"0"` 至 `"3"`。可选字段可能省略，数组可能为 null，渲染时以 `value ?? []` 归一化。不要用 JSON 字段名推断未定义行为。

HTTP 200 的命令响应可能是业务失败：`{"request_id":"…","code":"OK","data":…}` 或 `{"request_id":"…","code":"STALE_WINDOW"}`。业务成功才读取 data。解析错误 400/INVALID_PARAMETERS，未认证 401/UNAUTHENTICATED，限流 429/RATE_LIMITED；查询接口业务失败使用 400 和 `{code}`。关闭中的登录可能为 503/SERVICE_UNAVAILABLE；不存在路由和关闭的开发登录为 HTTP 404，未必 JSON。每 token 认证 HTTP 请求与 WS 命令共享每分钟 240 次限额。

## 命令

命令和 WebSocket 认证的 `protocol_version` 固定为 `v1.0.0`；`/v1` 为路由主版本前缀。

共同必填：`protocol_version:"v1.0.0"`、`request_id`（非空，至多 128 字节）、`type`。其余按表提供；无关字段省略。以 user + request_id 幂等，成功持久化，业务拒绝不占 ID。重试须保留整个原请求，不更换字段或 ID；相同 ID 内容不同返回 REQUEST_CONFLICT，不能复用到新动作。

| type | 额外字段 | 成功 data／前提 |
| --- | --- | --- |
| room.create | engine_id、config，可选 verification_policy、bot_count | Room；riichi 使用 config={}，leping 使用 hands／payment_cap；策略 participants（默认）/public/never |
| room.bots | room_id、bot_count（0～3，机器人总数） | Room；仅房主在等待阶段调整，不能挤走真人 |
| room.join | room_id、join_code | Room；等待中的好友房 |
| room.seat | room_id、target_seat、target_user（空座传空字符串） | Room；等待阶段换位或创建换位申请 |
| room.swap.accept | room_id、swap_id | Room；仅被申请人同意 |
| room.swap.cancel | room_id、swap_id | Room；申请人撤回或被申请人拒绝 |
| room.ready | room_id | Room；将本人设为已准备，匹配房最后一人准备时自动开场 |
| room.start | room_id | Room；好友房房主、四人且全员准备；开场可能短暂 preparing |
| room.leave | room_id | `{"left":true}`；仅等待阶段 |
| room.dissolve | room_id、session_id | Room；投同意票 |
| match.join | engine_id、config | Ticket；规则与冻结绑定精确匹配，策略只允许 participants |
| match.cancel | ticket_id | `{"cancelled":true}` |
| match.confirm | ticket_id、reservation_id | 未全员确认返回 Ticket，最后一人确认返回等待阶段 Room；随后统一用快照判断状态 |
| game.continue | room_id、session_id、continuation_id | 确认当前结算，所有真人确认或截止后推进；机器人不计入 |
| game.action | room_id、session_id、decision_id、action_id，可选 parameters | `{"session_id":"…"}`；仅当前本人的合法动作 |

机器人练习可在 room.create 提供 bot_count=1～3，机器人自动准备，其他席位可由真人加入；具体策略、权限、恢复与解散见[训练说明](training.md)。日麻与乐平均已提供策略；未注册策略的玩法添加机器人返回 BOT_UNSUPPORTED。`bot/` 用户身份保留给服务端，开发登录不接受该前缀。

好友房：创建 → 其他三人加入 → 四人分别 ready → 房主 start。匹配：join → Snapshot 出现 reservation → 15 秒内分别 confirm → 等待房间（可换位）→ 全员 ready 后自动开场；预留超时后已确认者保留排队时间，未确认者退出。不要把旧 ticket/reservation ID 用到下一次匹配。开始后断线不发 leave；服务按默认动作托管。解散多数票及离线关闭详见[解散协议](dissolution.md)。

```json
{"protocol_version":"v1.0.0","request_id":"create-1","type":"room.create","engine_id":"riichi","config":{}}
```

```json
{"protocol_version":"v1.0.0","request_id":"action-1","type":"game.action","room_id":"ROOM","session_id":"SESSION","decision_id":"DECISION","action_id":"ACTION","parameters":{}}
```

常见错误处理：STALE_WINDOW、STALE_SESSION、STALE_TICKET、STALE_RESERVATION、STALE_SWAP、STALE_CONTINUATION、INVALID_STATE、DEADLINE_EXCEEDED 时刷新快照；ILLEGAL_ACTION 时丢弃旧动作选项并刷新；ROOM_FULL、ALREADY_OCCUPIED、ROOM_NOT_FOUND、ROOM_CODE_UNAVAILABLE、FORBIDDEN 显示业务提示；VERSION_UNSUPPORTED 检查协议／引擎版本；SERVICE_UNAVAILABLE 保留原请求重试；CORRUPT_STATE、ENGINE_INVARIANT_BROKEN 停止自动操作并提示服务异常。实际 game.action 的场次不匹配当前实现也可能返回 INVALID_STATE。

## 等待阶段换位

仅房间 status=waiting 时允许换位，包括首次开局前以及完整场次（日麻半庄、乐平 16／24 局）结束并完成结算确认后返回好友房的准备阶段。场次运行中、发牌准备及任一局的结算继续阶段返回 INVALID_STATE。

`target_seat` 为目标席位字符串，`target_user` 必须与该席位当前成员身份一致，空座传 `""`；占位变化返回 STALE_SWAP；目标为本人席位、席位格式或范围无效、缺少 target_user 时返回 INVALID_PARAMETERS。存在空位时可直接移动至空位或与目标成员交换，满座时与真人交换必须先申请并由对方同意，机器人自动同意。每个房间同时保留一项申请，Room.seat_swap 可选，结构为 `{id,from,to}`，from/to 为用户身份。申请期间暂停准备、开场和其他换位；申请人可撤回，被申请人可拒绝或同意。成员加入、离开或机器人数量变化清除申请，旧 swap_id 返回 STALE_SWAP，其他成员操作申请返回 FORBIDDEN。换位成功后涉及的真人重新准备，机器人保持准备；房主身份不随座位变化。匹配房等待期间任一成员离开即关闭房间并释放所有资格。

## 房间短号与加入确认

room_id（Room.id）和 session_id 由后端独立生成 UUIDv7，分别标识房间和一次完整场次。Room.kind 为 friend/match。好友房 join_code 是默认六位、支持五至八位且保留前导零的数字字符串；同一好友房连续场次保持短号。匹配房无 join_code，不能通过 room.join 加入。

认证 `POST /v1/rooms/resolve`，正文 `{"join_code":"028461"}`，返回 `{room_id,join_code,host,count,capacity,status,joinable}`。该接口只预览，不占座；字段不包含牌局、绑定或完整成员。格式错误为 400/INVALID_PARAMETERS，不存在或冷却中为 400/ROOM_NOT_FOUND；未认证为 401。沿用当前 HTTP 限流。

确认预览后提交：

```json
{"protocol_version":"v1.0.0","request_id":"join-1","type":"room.join","room_id":"预览返回的永久房间ID","join_code":"028461"}
```

两项均必填且须仍相互绑定，不能只传 room_id 或把短号填入 room_id。预览后开场／满员分别返回 INVALID_STATE／ROOM_FULL；旧预览对应房间已关闭或短号重新分配时返回 ROOM_NOT_FOUND，不加入新房间。成功请求重试先返回原 receipt，当前成员资格以最新快照为准。

创建成功才分配并下发短号，游戏中保留但禁止加入；房间关闭后默认冷却 24 小时。新号优先，当前发号长度全部首次发放后才复用到期旧号。无法发号返回 ROOM_CODE_UNAVAILABLE，不占座或留下半创建房间。完整生命周期见[标识说明](room-identifiers.md)。

## 乐平接入

`room.create`／`match.join` 使用 `engine_id="leping"` 与 `config={"hands":16,"payment_cap":40}`；hands 可为 16／24，payment_cap 为 1～10000 整数。绑定和匹配键含完整配置，加入及重连应读取 Room／Ticket 的 binding.rules.normalized_config，不能用大厅当前选择覆盖。

`observation.version="leping/v1.0.0"`。public 提供 hand_id、hand_number（从 1 开始）、limit、dealer、turn、phase、decision_id、remaining、indicator（实体 ID）、bonus（0～33 牌面）、dice（两组双骰）、payment_cap、players、result?、final?。players 的 hand_count、hand?、melds、discards、bonus_discards、points 均以引擎为准。副露为 `{kind,tiles,from,discard}`，暗杠在公共局面 tiles=null，本人 private.melds 保留完整牌面；河牌为 `{Tile,Called}`，无日麻立直字段。

private 为 `{hand,drawn,melds,tenpai,waits,discard_waits,blocked,missed_pon:[bool×34],missed_win:[bool×34]}`；blocked 是打宝过圈限制，失碰／漏和是按牌面限制，不套用日麻振听。tenpai 为忽略当次过圈／漏和限制的结构听牌，waits 是与其同源的常驻手牌待牌；摸牌时移除 drawn 后判断，drawn=-1 表示没有摸入牌。waits 为 0～33 的 uint8 切片，线上编码为 Base64 或 null，客户端解码后使用数字数组。discard_waits 见[提牌提示](#提牌待牌提示)。这些字段只对本人可见，不保证当前可和或待牌仍有余张。

合法动作使用 leping.discard/chi/pon/minkan/ankan/kakan/tsumo/ron/reward/pass，**parameters 是 `{Kind,Tiles,Meld}`，保留大写首字母，Tiles 可为 null，Meld 是加杠副露索引**；与日麻参数格式不同，必须完整原样回传。kan_choice 窗口 tsumo 表示杠开，可 pass；抢杠在后续响应窗口。不得由前端重排杠／和／碰／吃优先级。

result 包含 hand_id、reason、winners、source?、tile?、scores?、transfers、ledger_batches；tile=0 是有效实体，不能按布尔值忽略。scores 为 `{natural,patterns:[{name,base,dealer}]}`；基础分可受庄闲倍率影响，候选牌型不可相加。transfers 为 `{from_account,to_account,amount}`，实际支付已处理打宝和逐笔封顶；客户端仅汇总真实转账，不重新计分。final 为 `{seat,points,rank}`，无日麻马点与百分位成绩。全部当前契约与限制见[乐平引擎说明](../rules/leping/engine.md)。

## WebSocket 与同步

浏览器连接同源 `/v1/ws`，HTTPS 页面使用 wss。token 不放 URL；连接后 5 秒内首帧：

```json
{"protocol_version":"v1.0.0","token":"TOKEN"}
```

认证后先收到 `{type:"snapshot",sequence:1,data:Snapshot}`，随后客户端直接发送上文命令对象，服务端返回 Response，并按需推送 Snapshot。按 `message.type === "snapshot"` 分流，否则按 request_id 关联命令响应。认证或首帧版本错误会断开，不保证返回 JSON 错误。WS 非法 JSON／未知信封字段也直接断开。

每用户新连接替换旧连接。服务每 250ms 检查视图变化，仅变化时增加当前连接 sequence；每 20 秒 ping，浏览器自动 pong，无需应用层回复。客户端重连需重新首帧认证，sequence 从 1 开始，完整替换旧状态，不向服务请求 sequence 补发。连接没有应用层 ready 消息，首个 snapshot 即可视为可用。收到 token 失效后重新登录并重连；其余断开用有上限的退避重试。

命令响应成功不等于已收到最终局面，绘制以最新 Snapshot 为准。HTTP 客户端可在动作成功后主动取 snapshot；WS 客户端持续接收推送。网络确认丢失先用原 request_id 重发；期间可能已自动超时，快照为最终依据。认证 HTTP 调用及 WS pong 均刷新在线活动；无 WS 的页面每 30 秒调用 presence，后台标签页计时可能受浏览器节流影响。

## Snapshot、Room、Ticket 与 View

Snapshot：`{rooms:Room[]|null,ticket?:Ticket,reservation?:Reservation,views?:View[]}`，只含本人所属房间。Room：`{id,host,kind,join_code?,binding,members:[{user,seat,ready,name?,bot?}],status,session_id?,verification_policy,presence_since,dissolution?,votes?,seat_swap?,continuation?}`。status 为 waiting/running/closed；Room.continuation 可选，结构为 `{id,deadline,confirmed:{用户ID:true}}`，表示等待真人确认的结算屏障。单局结束等待确认后才推进下一局；整场结束时仍保留 running 房间及 ended View，直到确认／截止后好友房回 waiting，匹配房关闭并释放成员。

binding：`{descriptor,rules}`。descriptor 包含 engine_id、engine_version、implementation_id、artifact_digest、api_version、state_version、event_version、view_version、min_seats、max_seats、config_schema?、deal_protocol；rules 包含 ruleset_id、ruleset_version、normalized_config、config_hash、match_key、seat_count、initialization_schema?。客户端不构造绑定，由创建／匹配后的 Room/Ticket 保存和展示。

Ticket：`{ticket_id,user,binding,entered,reservation?,confirmed}`；注意 ticket.reservation 是预留 ID 字符串，而 Snapshot.reservation 是 `{id,users,deadline}` 对象。

View：`{session_id,status,observation,timers,audit?,commitments?}`。status 包括 preparing/running/paused/ended/cancelled，回放为 replay。observation 为 `{version,public,private?,actions?}`，public/private 直接是 JSON 对象，**不是 base64 或 JSON 字符串**。preparing 时可能没有完整牌局，等待下一快照。timers 为 `[{id,kind,generation,deadline}]`，kind=decision/continue；按 id 对应公共 decision_id，截止显示只作参考。回放 timers=null，无可操作含义。

## 日麻视图与操作

当前 `observation.version="riichi/v1.0.0"`，必须识别版本再渲染。public 字段：

| 字段 | 含义 |
| --- | --- |
| hand_id / hand_number | 单局 ID／从 0 开始的局序，0–3 东场、4–7 南场，后续按规则延长 |
| dealer / turn | 当前庄家／轮到的席位字符串 |
| honba / riichi_sticks / remaining | 本场／供托根数／活牌墙剩余数 |
| phase / decision_id? | turn/response/settlement/entropy/ended；decision_id 是当前动作窗口 |
| players | 按席位顺序四人，字段 seat/points/hand_count/melds/discards/riichi/double_riichi，按规则亮牌时附 hand |
| indicators / ura_indicators? | 宝牌／允许公开后的里宝指示牌实体 ID，二者顺序对应 indicator_positions |
| indicator_positions | 已公开表指示牌对应的物理位序 0～4，长度等于 indicators；加杠延迟翻牌可能留下空位，不得按数量猜测位置 |
| kan_proposal? | 杠提案，字段保留 Go 大小写：Seat/Kind/Tile（Tile 是牌种） |
| result? / final? / final_settlement? | 单局／终局及明细，见[结算展示](settlement.md) |

private 为 `{hand:[TileID…],drawn:number,tenpai:boolean,waits:base64|null,discard_waits:object|null,furiten:{discard,temporary,riichi,tiles:base64|null}}`。drawn 是摸到的实体 ID，-1 表示没有；waits 与 furiten.tiles 的逻辑值为 0～33 的牌面编号；线上 JSON 为 Go uint8 切片的 Base64 字符串（或 null），例如 "HA==" 表示 [28]。客户端在快照入口解码为数字数组后使用，不按实体 ID 或普通字符串处理。实体 TileID 集合另有数字数组编码。tenpai 是结构听牌，不保证有役、余牌或可以荣和。摸牌时以移除 drawn 后的常驻手牌计算，出牌后以当前手牌计算；吃碰后尚未弃牌且无 drawn 的十四张状态不宣称听牌。discard 表示当前任一待牌曾被本人打出，包含被鸣走的历史弃牌；tiles 是这些相交牌面，禁止所有荣和而非仅所标牌面。temporary 为同巡见逃，riichi 为立直见逃；均不禁止自摸。本人以外的公共视图不含上述听牌／振听信息。河牌对象为 `{Tile,Called,Declaration}`；副露对象为 `{Meld,From,Discard}`，Meld 为 `{Kind,Tiles}`，Kind 是 chi/pon/open_kan/closed_kan/added_kan，Tiles 为实体 ID 数组；From 和 Discard 表示来源席位索引与来源河牌索引。不要擅自转换大小写。客户端不接收他人未公开暗手。

实体 TileID 为 0–135 的整数，牌种 `Math.floor(id/4)`；0–8 为万、9–17 为筒、18–26 为索，27–33 为东南西北白发中；每种四张。当前赤五实体为 16（万）、52（筒）、88（索），编码约定见[牌例与实体编码](tiles.md)，不要把相同牌种的不同实体合并提交。对外 JSON 的手牌是数字数组。

`actions` 为 `[{action_id,action_type,parameters?}]`，action_type 使用 riichi.* 命名空间。按服务端选项绘制弃牌、立直、自摸、荣和、吃碰杠、过及九种九牌按钮，不在客户端重新裁决。parameters 的可选字段为 `tiles`（实体 ID 数组）与 `meld_index`（原副露索引，用于加杠）；客户端可用这些字段呈现牌选项。提交时 parameters 可省略、{} 或原样回传当前选项；action_id 已绑定实体牌选择，不得改牌。没有 actions 时禁用操作，不能根据 public.turn 推断自己可行动。结算及场次结束后的操作见[结算确认](#结算确认)。

## 对局记录、回放与验证

Record 为 `{id,status,binding,steps,result?,verification_policy?,commitments?,review_available}`。列表按 ID 排序，不代表时间排序。逐步请求 replay，步数代表已提交引擎转移，可能是响应收集或自动推进，不等同一张弃牌。单步 replay 接口仅本人视角；分页 review 支持下述明牌模式，两者均不能用动作按钮发实时命令；结果详细结构见[结算说明](settlement.md)。

审计响应含 history_scope 和 checked_from_revision，区分在线当前段检查与完整场次检查；GET /v1/audit/{session} 固定返回完整检查。响应字段及锚点复核见[状态审计](audit.md)，验证材料、公开策略与错误码见[发牌验证](fairness.md)。客户端可保留 revision/record_digest 锚点并在后续审计时复核；不要将 commitment 摘要误作随机种子。正常结束前不可下载完整随机材料，cancelled 不等同正常 ended。

## 浏览器最小接入

以下用于同源开发页面，展示登录、快照分流与合法动作发送；生产身份及完整 UI 另行实现。

```js
const login = await fetch('/v1/dev/login', {
  method: 'POST', headers: {'Content-Type': 'application/json'},
  body: JSON.stringify({user: 'alice'})
});
if (!login.ok) throw new Error(`login HTTP ${login.status}`);
const {token} = await login.json();
const ws = new WebSocket(`${location.protocol === 'https:' ? 'wss:' : 'ws:'}//${location.host}/v1/ws`);
let current;
ws.onopen = () => ws.send(JSON.stringify({protocol_version: 'v1.0.0', token}));
ws.onmessage = ({data}) => {
  const message = JSON.parse(data);
  if (message.type === 'snapshot') {
    current = message.data; // 全量替换；此处触发渲染
  } else {
    console.log(message.request_id, message.code); // 关联待确认请求
  }
};
function sendAction(view, option, room) {
  const request = {
    protocol_version: 'v1.0.0', request_id: crypto.randomUUID(), type: 'game.action',
    room_id: room.id, session_id: view.session_id,
    decision_id: view.observation.public.decision_id,
    action_id: option.action_id, parameters: option.parameters ?? {}
  };
  ws.send(JSON.stringify(request));
  return request; // 网络确认丢失时保留整个对象重试
}
```

联调验收仍需四个真实 HTTP/WSS 客户端完成完整半庄、重连、托管、匹配与结算展示；文档和示例不代表此验收已通过。

## 结算确认

```json
{"protocol_version":"v1.0.0","request_id":"continue-1","type":"game.continue","room_id":"ROOM","session_id":"SESSION","continuation_id":"CONTINUATION"}
```

continuation_id 必须来自最新 Room.continuation；不允许填入 hand_id 或 decision_id，也不允许在其他命令携带此字段。首次确认写入房间和幂等结果，不改变引擎 revision、结算和账目；最后一位真人确认才提交一次内部 continue。确认丢失使用相同请求重试，重复点击不重复记分。旧场次、旧屏障、非成员及已截止请求分别按目标校验拒绝。确认名单和原截止时间持久化，重连／重启不延长。等待期限为宿主 settlement 时限，机器人不占确认名额。终局确认或截止只完成房间状态转换，好友房清空当前场次 ID、保留成员并返回准备阶段，匹配房关闭并释放成员资格；均不再次结算或调用引擎。

## 提牌待牌提示

日麻与乐平的 private.discard_waits 为对象：键为手牌弃牌实体 ID 字符串，值为弃牌后结构待牌的 uint8 类型集合（0～33），线上 JSON 编码为 Base64 字符串，例如 {"108":"HA==","115":"Gw=="} 表示弃 108 后待 28、弃 115 后待 27。客户端投影后才是数字数组，没有待牌的键省略。仅本人当前十四张出牌回合有值；公开观察不包含私有字段。客户端在本人提起合法可弃手牌时显示对应待牌及基于可见实体计算的未见张数；无对应键时不显示，不改变牌桌高度。计数对实体去重，选中牌仍算已知，隐藏暗手／暗杠与未公开里指示不参与，赤五和普通五合计四张。只有 actions 中出现合法和牌动作时点亮和牌操作，不通过 discard_waits 推断本次能和牌。此字段不承诺牌墙仍有该牌、日麻已有起和役或当前允许荣和，也不绕过乐平过圈／漏和限制，实际和牌以 actions 为准。

## 分页明牌回放

GET /v1/review/{session}/hands 返回 `{session_id,binding,members,review_available,hands}`。每局包含 `{hand_id,number,progress,status,start_step,end_step,steps,changes,result?}`；number 从 1 开始，progress 为引擎原始风局／庄家／本场信息。边界来自 hand_started／hand_ended 生命周期，start_step、end_step 为整场历史下标（从零开始、两端包含），中间继续确认和下一局准备不归入已结束单局；连庄以不同 hand_id 区分。未结算局按场次标为 in_progress／paused／interrupted，不伪造结算；changes 汇总该局全部账本转账（包括局内立直供托），账号可能含供托池。目录仅限参赛者，包含公开摘要，不包含暗手或随机材料。

GET /v1/review/{session}?hand_id=…&mode=all|self&from=0&limit=32，hand_id 必填，mode 默认 all，from 为所选单局内从零开始的转移下标，limit 为 1～64（默认 32）。仅该场次参赛用户可访问。all 要求原场次为 ended 或 cancelled；正常结束和解散后的原参与者均可查看四家手牌，与 verification_policy 无关。进行中、准备和暂停不开放明牌（合法分页请求返回 REPLAY_NOT_AVAILABLE），不将单局结算当作整场结束。非参赛者始终无权访问，公开分享未实现；随机材料的下载仍按独立验证策略控制。self 始终只返回请求者本人视图，保留现有单步 replay 的访问边界。

响应为 `{session_id,hand_id,start_step,session_steps,steps,from,mode,binding,members,frames:[{step,session_step,revision,views:[{seat,observation}]}]}`。steps／from／step 均为单局内下标或长度；session_steps 为整场长度，session_step = start_step + step，revision = session_step + 1。分页在该局末帧截断，不跨入下一局。客户端 x/y 计数从 1 开始显示，提交查询前减 1；接口的 from、step 和 session_step 仍从 0 开始。`/v1/replay/{session}/{step}` 本人单帧接口仍使用整场下标。members 为原场次的席位／昵称／机器人标记；all 每步含各席位自己的观察，self 仅含本人一席。observation 沿用原绑定 view version，内层待牌编码同原接口，actions 清空；不返回内部状态、规则事件原文、种子、盐或计时器。客户端将授权后的各席位 hand／drawn／本人副露合并为四家明牌，也可仅显示指定玩家当时的观察。

返回前先审计捕获的不可变场次，再从整场初始事件归约到所选单局分页结束，每一步编码摘要必须与保存的历史一致；分页不改变对局。缺失权限为 FORBIDDEN，非法范围／模式为 INVALID_PARAMETERS，损坏历史为 CORRUPT_STATE。steps 表示引擎转移，包含响应处理；客户端按相邻状态展示摸牌、手切／摸切等，不能将每一步假定为一次弃牌。

已结束／取消场次的校验不持房间锁，避免阻塞同房间后续新场次；进行中场次仍在锁内校验以保护审计版本。当前保留整场审计链与精确缓存，未增加单局检查点或单局审计报告。晚局分页仍有前缀归约 CPU 开销，分页并不代表按单局直达。
