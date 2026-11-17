# 日麻场次引擎契约

`rules/riichi` 实现 `mahjong/pkg/engineapi.Engine` 并注册到通用宿主。规则依据见[日麻预设](../../docs/rules/riichi.md)，玩法、引擎和各编码版本统一见[版本表](../../docs/versions.md#当前版本)。

## 输入与确定性

Normalize 只接受默认空配置（未传或 `{}`），规范化结果固定为 `{}`；Start 初始化同样只接受空对象。不接收客户端指定牌墙、初始点数、庄家或场次状态。规则取[项目预设](../../docs/rules/riichi.md)，纯计算能力见[计算契约](calculation.md)，通用宿主边界见[引擎 API](../../docs/engine-api.md)。

StartRequest 必须提供非空 session_id、四个不同的稳定席位、完整规范化规则绑定、32 字节随机材料，以及 `hand_id=session_id+"/hand/1"`。初始庄家通过首局材料的独立域推导，后续牌墙使用固定 `sha256-fy/v1.0.0` 洗牌。每次需要新牌墙时用 Runtime.Entropy 请求独立材料并明确下一局 hand_id；不读系统时钟、网络、数据库或隐式随机源。

Start 和 Handle 不修改输入状态，相同输入得到相同输出。每次成功转移 revision 加一，失败不产生候选变化。Input.expected_revision 必须匹配，决策 ID 和定时器代次限制操作窗口；用户到席位映射及实际时间判定由宿主完成。

## 生命周期与等待

状态阶段包括 turn、response、settlement、entropy、ended。每个稳定的未结束状态等待合法决策、结算继续屏障或随机材料。Start 产生 session_started 和 hand_started；后续手牌、庄位和整场推进由引擎产生对应生命周期输出。宿主只消费标准账目、调度和生命周期，不按日麻动作名裁决。

回合及响应窗口 ID 在场次内唯一。多人响应逐个收集，同一窗口内其他玩家的尚有效选项不因一次响应提交而失效；窗口结束后统一按荣和／鸣牌优先级裁决。timeout 将未响应者转为规则默认动作，continue 推进结算屏障。服务端当前时限见[后端说明](../../docs/backend.md)。

账户在 Start 初始化；立直、本场、供托、和牌、流局及终局支付使用 LedgerBatch，最终马点等通过公开终局结果表达。详细番符、宝牌、支付与最终成绩构成是状态和事件的一部分，按相同转移持久化，契约见[结算明细](../../docs/settlement.md)。

## 玩家视图与动作

Observe 返回 JSON 对象形式的 Public、本人 Private 和 Actions，不公开未按规则亮出的他人暗手、牌墙或随机种子。局末亮牌范围按规则预设，不因结算明细扩展而扩大公开范围。公共局面、私有字段、实体牌编码和 JSON 大小写以[客户端 API](../../docs/api.md#日麻视图与操作)为准。

Actions 使用 `riichi.*` 命名空间，包含 action_id、action_type 和可选 parameters。action_id 已绑定实体选择；parameters 只能省略、空对象或与该选项一致，不能替换实体牌。响应选择仅对当前本人 decision_id 有效。弃牌、立直弃牌、吃碰杠、荣和、自摸、过和九种九牌均按服务端返回的合法选项发送。

## 编码、恢复与回放

Encode 产生带 schema 和精确字节摘要的 StateBlob。Decode 拒绝未知 schema、摘要错误及不满足状态不变量的数据；Reduce 从 nil 和初始化事件开始，按事件前摘要验证及归约至相同状态。私有事件是服务端恢复材料，不能直接作为客户端广播。

宿主恢复、回放和审计必须匹配完整引擎绑定。当前场次可 Decode／Reduce 恢复，也可由原 StartRequest 和接受的 Input 确定性重跑，不重新抽取随机数或重记账。停止或取消使用宿主独立事件，不冒充正常完赛。

验证入口为 `engine_test.go` 的完整半庄、固定局面、响应、超时、恢复／Reduce 与私有视图，`riichi_test.go` 的计分和牌墙金标，以及 `breakdown_test.go` 的结算核算。当前实际执行结果和未覆盖组合见[测试记录](../../docs/testing/records/2026-11.md)。

## 本人状态与自动操作接入

私有视图提供 tenpai、waits 和 furiten（discard／temporary／riichi／tiles），格式及摸牌前常驻手牌语义见[API](../../docs/api.md)。公共局面不公开他家听牌和振听。前端自动和牌只选择合法 tsumo／ron／drawn discard／pass，不增加引擎命令或修改超时策略。

## 公开指示牌位序

公共视图提供 indicator_positions，与 indicators／允许公开后的 ura_indicators 一一对应，取值 0～4。按 Revealed 的真实物理索引下发，加杠延迟翻牌时保留空位；不输出未翻指示牌或里牌身份。

私有视图提供 discard_waits：仅本人十四张出牌回合按弃牌实体下发结构待牌类型，换选牌时供客户端预览。没有待牌的实体省略；类型切片在线上 JSON 编码为 Base64，客户端解码后使用数字数组；同牌面共用确定性计算，观察不改状态、不使用其他玩家隐藏牌或牌墙余量，不改变合法和牌与计分判定。详见 [API](../../docs/api.md#提牌待牌提示)。
