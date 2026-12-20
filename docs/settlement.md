# 结算数据与展示

本文定义日麻结算明细字段、单位与核算方式，并说明乐平展示边界。当前玩法、引擎和视图版本见[版本表](versions.md#当前版本)，画面交互见[客户端说明](client.md#操作时间与结算显示)。

## 接入与数据格式

日麻实现为 `rules/riichi`，计分依据见[计算契约](../rules/riichi/calculation.md)，恢复与回放遵守[完整场次绑定](versions.md#严格场次绑定)。

结算内容从本人快照 `views[].observation.public` 获取：`result.scores` 按 `result.winners` 相同次序排列，`result.settlement` 为整局支付明细。和牌时显示获胜者已公开的手牌、副露及和牌张；分解只解释获胜者手牌。未结束时没有 result，不因新增明细公开牌墙、其他暗手或未公开里宝牌。已完成场次回放在相应结束步骤返回同样明细。

Evaluation 的 Yaku、Han、Fu、Yakuman、Dora、Payment 采用大写字段名。计分明细字段为 `scores[].breakdown`，版本 riichi/score-breakdown/v1.0.0，内部字段采用 snake_case。客户端依靠当前 schema 和明细 version 渲染。

## 牌型、番与宝牌

`Yaku` 保留各役的 Name、Han、Yakuman；名称为稳定机器标识，由客户端映射中文。breakdown.yaku_han 是普通役番合计，han 是含有效宝牌的总番，yakuman 是役满倍数。普通和牌应满足 `yaku_han + bonus.total = Han`；役满忽略普通番和宝牌。

`shape` 给出本次最高收入解释的雀头、面子和和牌归属。groups 中 kind 为 sequence／triplet／kan，tile 为起始牌面，open 表示本次计符时视为明；荣和完成的刻子会标为明刻，不代表破坏门前清。winning_group 是组下标，-1 为雀头，-2 为七对子／国士等特殊牌形；pair 不适用时省略。仅返回实际选择的解释，避免把不同分解的符混加。

`bonus` 分类：

| 字段／kind | 含义 |
| --- | --- |
| dora | 首枚表指示牌对应的宝牌枚数 |
| kan_dora | 其余已生效表指示牌对应的杠宝牌枚数 |
| ura | 首枚里指示牌对应的里宝牌枚数 |
| kan_ura | 其余已生效里指示牌对应的杠里宝牌枚数 |
| aka | 暗手及副露中的赤五枚数 |

items 按指示牌逐行给出 indicator、dora（对应宝牌牌面）、tiles（命中实体）、count；赤五另列一行。重复指示牌可使同一实体在不同项重复计番，赤五也能同时是表／里宝牌；这是有效叠加，不去重。指示牌为通用牌面编号，实体为通用 TileID，解释见[牌例记法](tiles.md)。只包括已经生效的指示牌；里宝牌仅立直／双立直和牌提供。

counted=false 表示役满：可以核对已允许公开的宝牌枚数，但 bonus.total 与 Dora 均为零，不追加番数。counted=true 时五类枚数之和等于 total。

## 符数

`fu.items` 每项包含 kind、fu，相关牌面 tile、面子下标 group，以及计符 open 标记。种类包括 base（底符）、menzen_ron（门前清荣和加符）、tsumo、dragon_pair、seat_wind_pair、round_wind_pair、tanki／kanchan／penchan、triplet、kan、open_ron_minimum。同一连风雀头分别列自风和场风两项，各 2 符。

- 普通牌形 rule=standard：items 合计为 raw，向上取整增量为 rounding；`raw + rounding = total = Fu`。
- 平和自摸 rule=pinfu_tsumo：固定 20 符，不另列自摸 2 符。
- 七对子 rule=chiitoitsu：固定 25 符，不取整到 30。
- 役满 rule=yakuman_not_applicable：不使用符数计算，total 为零，客户端显示“役满／不计符”。

例如门前清荣和 `123m456p789s111z55p`，以 5p 单骑和牌：底符 20＋门前清荣和 10＋幺九暗刻 8＋单骑 2＝40 符。连风雀头、荣和完成刻子及暗杠均按实际分解逐项列出。

## 基本点和支付

`points` 包含 formula、raw_base（适用且可安全表示时）、base（封顶后的基本点）、limit（none／mangan／haneman／baiman／sanbaiman／kazoe_yakuman／yakuman）。普通牌形公式为 `Fu * 2^(Han+2)`；役满为 `8000 * 倍数`。13 番以上不展开 raw_base，保留公式及上限，避免无意义的大整数。

terms 只列实际和牌方式对应的标准支付：ron／tsumo、付款方角色、multiplier、before_rounding、rounding、amount。百点向上取整满足 `before_rounding + rounding = amount`。each_child 为庄家自摸时三位子家各付，each_other_child 为子家自摸时另外两位子家各付。这是未含本场、供托及包牌调整的标准支付，实际转账以 settlement 为准。

`result.settlement` 版本 riichi/settlement-breakdown/v1.0.0，unit=points：

- honba 为本场数，riichi_sticks 为结算前供托根数。
- lines 每条列 from、to、base（基础支付额，非基本点）、honba（追加点数）、deposits（供托点数）、amount、reason，满足 `base + honba + deposits = amount`。
- reason=hand 为普通支付，responsibility:daisangen／responsibility:daisuushii 为责任支付，deposits 为供托。多家荣和分别列实际付款人及收款人；供托只付给按规则确定的最近赢家。
- balances 列每席及供托账户的 before、change、after，满足 `before + change = after`。各账户 change 等于 lines 对应流入减流出，包含供托账户时总和为零。

荒牌未听罚符 reason=noten；流局满贯保留实际基础及本场付款行，且不生成未听罚符或领取供托。流局满贯的 scores 为固定满贯支付，不伪造和牌分解及符明细。九种九牌等无支付结果仍可显示零变动。

## 半庄最终成绩

`final[].calculation` 显示 return_points=30000、difference_points、point_score_hundredths、uma_hundredths、oka_hundredths、total_hundredths。后三项以百分之一分为整数单位：`(最终点数-30000)/10 + 马点百分值 + 头名奖励百分值 = result_hundredths`。客户端显示时除以 100，禁止按桌面点数单位直接显示。

若终局仍有供托，`final_settlement` 独立给出最终供托转账，reason=final_pool；先应用 result.settlement，再应用 final_settlement，才与最终点数一致。最终点数已包含供托，不再重复加一次。排名及同分顺序仍按冻结规则执行。

## 结算画面与继续

客户端按[结算展示流程](client.md#操作时间与结算显示)展示服务器返回的牌型、役、番符与实际余额变化，不自行重算支付。进入下一局后移除上一局结算入口，历史结算通过回放查看。所有真人确认或截止后才推进；整场结束的确认只完成房间状态转换，不重复应用结算，详见[结算确认 API](api.md#结算确认)。

## 乐平展示

React 对 leping/v1.0.0 使用独立结算组件，按 result.transfers 实际逐笔支付汇总本局净收支，展示无宝解释／宝牌替代、候选牌型基础分、逐笔封顶、公开手牌、和牌张及最终积分排名。不会把候选牌型相加，也不套用日麻番符、供托或马点。四宝讨赏／流局单独标识，继续与最终回房沿用宿主屏障；契约见[API](api.md#乐平接入)。

## 指示牌区与翻里宝牌

日麻牌桌展示上下层完全重合、以底部厚度和阴影表示的五墩表／里指示牌区，结算中展开表／里：开局一张表指示牌、最多四张新增杠指示牌；每墩下层为对应的里指示牌。该区为王牌中的十张指示牌，不模拟另外四张岭上牌或未公开牌的身份。牌位宽高固定，局中按已公开的 indicator_positions 原位翻开，不依据杠副露数量提前翻牌；加杠延迟翻牌形成的空位保留。

当前日麻结算弹窗只有和牌 result（ron／tsumo）和公开 ura_indicators 才先进入独立翻里宝牌画面，以短暂错开时序翻面展示，约 2.2 秒后自动承接牌型、役、番符、宝牌与点数详情，也可点击查看立即进入；没有里牌数据则保持牌背，不从番数或其他牌推算。重复快照与下一局准备阶段的旧结算不重新播放，重开当前局结算直接展示已公开牌面。翻牌阶段主按钮先进入结算详情，详情阶段再确认继续，不改变结算屏障或支付；减少动态效果设置跳过专用翻牌阶段，直接展示结算。乐平直接展示赢家的和牌手牌、牌型与实际净收支，不插入日麻翻宝或番符阶段。

役牌及符明细的中文名称映射见[日麻中文术语](client.md#日麻中文术语)，展示不改变机器标识或实际支付。
