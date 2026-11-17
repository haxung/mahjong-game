# 审计性能基线（历史）

本文迁入原审计契约中的测量，原文未提供独立执行日期，沿用其环境、版本语境、命令和结果，不补推日期或重跑结论。文中“当前”“文首”沿用原记录语境；现行检查范围见[审计契约](../../audit.md)，当前性能需按[指南](../performance.md)重新采样。

## 耗时测量

以下是兼容清理前的既往测量，不是当前实现和存储格式 5 的验证结果；原轮次未重跑这些日麻性能基准；当前乐平引擎／宿主的分层实测另见[测试记录](2026-11.md#乐平耗时定位与性能基准2026-11-06)。

Go 1.26.10，linux/amd64，环境报告 CPU 为 Genuine Intel(R) CPU 0000 @ 3.00GHz，GOMAXPROCS=12。使用 `internal/backend/audit_benchmark_test.go` 的固定种子日麻引擎托管对局，包含正常发摸牌、超时响应、结算与下一局材料。对保存后再解码的 Session 分别测缓存命中与清空缓存后的重跑，每组 10 次，重复 3 轮。优化前基线如下，取三轮 ns/op 均值的中位数，不是单次请求延迟的 P50/P95。

| 已提交转移数 | 缓存命中 | 清空缓存后完整重跑 |
| --- | --- | --- |
| 1 | 0.48 ms | 1.35 ms |
| 100 | 13.5 ms | 115 ms |
| 500 | 79.2 ms | 643 ms |
| 1135（该固定半庄结束） | 181 ms | 1449 ms |

命令：

```sh
GOCACHE=/tmp/mahjong-go-cache make test PACKAGES='./internal/backend -run=BenchmarkAudit -bench=BenchmarkAudit -benchtime=10x -count=3'
```

仅计 auditSession 自身时间和分配，排除了局面生成、数据库读取、网络和房间锁排队，也没有计入后续候选摘要创建或整个命令处理。该场由超时一次处理多家未响应选择，真人分别提交响应时记录数可能更多；1135 不是场次记录上限。固定种子的单场基准不能替代多房间、SQLite／PostgreSQL、HTTP/WSS 的延迟分布和容量测试。

### v2 优化结果

相同环境、样本及 10 次 × 3 轮方法的结果如下；每格为三轮 ns/op 的中位数：

| 已提交转移数 | 缓存命中 | 冷缓存完整重跑 | 新转移凭据创建 | 已存候选验证及提升 |
| --- | --- | --- | --- | --- |
| 1 | 0.018 ms | 1.04 ms | — | — |
| 100 | 0.192 ms | 101 ms | 0.342 ms | 0.197 ms |
| 500 | 0.979 ms | 549 ms | 0.694 ms | 0.979 ms |
| 1135 | 2.59 ms | 1275 ms | 1.39 ms | 2.86 ms |

半庄末缓存命中从约 181 ms 降至 2.59 ms（约 70 倍），单次分配从约 125–131 MiB 降至 0.46 MiB。新增凭据创建单独测量，包含新增记录、当前头部及随机材料复制与摘要；候选提升包含完整历史比较。两项不能当成整个在线命令的耗时，命令还包含前置审计、规则执行、持久化等步骤。

增量路径补充命令：

```sh
GOCACHE=/tmp/mahjong-go-cache make test PACKAGES='./internal/backend -run=BenchmarkAudit -bench=BenchmarkAuditIncrement -benchtime=10x -count=3'
```

上述测量对应分段优化之前的完整比较实现；当前段外的篡改检测时机见原审计契约。既往测量中无检查点的完整重跑约 1.27 秒；重跑仍在房间锁内，当前版本耗时需重新测量。数据读取与 JSON 解码、同房间排队及多房间 CPU／GC 竞争尚需端到端压测；这些微基准不构成响应时限或容量承诺。

### 快速恢复基准

同前述环境、样本和 10 次 × 3 轮方法：1135 次转移的完整重跑约 1275 ms，检查点验证与链重建约 149 ms（约 8.6 倍加速），分配约 63 MiB。检查点签名单独约 0.54 ms；不包含提交前证据比较、存储及网络。既往包含提交前完整证据比较与签名准备的独立 prepare 基准约 4.46 ms、分配约 1.09 MiB；这是启用检查点后的额外提交开销，不是整个动作延迟。恢复仍需 O(历史长度) 扫描，当前实现包含 JSON 编码、哈希及不可变缓存构建，尚非常数时间加载。完整 Recover 另有存储、绑定检查及材料检查，此处只测 auditSession，不能当作服务总启动时间。

```sh
GOCACHE=/tmp/mahjong-go-cache make test PACKAGES='./internal/backend -run=BenchmarkAudit -bench=BenchmarkAuditCheckpoint -benchtime=10x -count=3'
```

## 发牌承诺历史验证

本段迁入原发牌契约，原文未注明独立日期；保留当次检查范围。

发牌承诺实现阶段的历史验证：全仓 make test、make test-race、make vet 和 make fmt-check 通过。对 ./internal/... ./pkg/... ./cmd/... 执行 make lint 为 0 issues；全仓 lint 仍报告 rules/riichi/score.go 两项 QF1001 表达式简化建议，未在本次修改规则计算。PostgreSQL 专项因未配置测试数据库跳过。后续全仓 lint 及其他验证结果见[测试记录](2026-11.md)，本段保留该阶段结果，不代表当前仍有这些 lint 问题。
