# 性能验证指南

本文保存基准入口、采样方法和解释边界；执行结果按月份写入[测试记录](../testing.md#执行记录)，不在本页维护耗时结论。

## 乐平性能定位

当前基准位于 internal/backend/leping_benchmark_test.go，使用最新乐平引擎与确定性 24 局超时输入。纯引擎整场基准包含 Start／Handle 的真实检查与事件生成，排除宿主、Observe、AI、存储、网络及人为等待；分层基准另测私有 Observe、编解码、机器人选择、定向存储上下文、场次头编解码、热审计、宿主快照及空闲 tick。实际结果与范围见[测试记录](records/2026-11.md#乐平耗时定位与性能基准2026-11-06)。

```sh
make test PACKAGES='./internal/backend -run=NONE -bench=BenchmarkLepingEngineMatch -benchtime=3x -count=3 -benchmem'
make test PACKAGES='./internal/backend -run=NONE -bench=BenchmarkLepingPipeline -benchtime=10x -count=3 -benchmem'
make test PACKAGES='./internal/backend -run=NONE -bench=BenchmarkLepingPipeline/.*/host -benchtime=5s -count=1 -benchmem -cpuprofile=/tmp/leping.cpu -memprofile=/tmp/leping.mem -o /tmp/leping-profile.test'
make pprof PROFILE=/tmp/leping.cpu PPROF_ARGS='-top -cum'
make pprof PROFILE=/tmp/leping.mem PPROF_ARGS='-top -cum -alloc_space'
```

`revision_N` 是固定材料与输入产生的采样步，具体 N 由当前引擎执行结果决定，不是记录上限。CPU／分配采样涵盖夹具准备，ns/op 的计时另排除了准备；alloc_space 是累计分配，不是常驻内存峰值。基准无数据库或浏览器，不作为端到端延迟及容量承诺；不得通过关闭裁决、证据校验或改写已有场次取得对比结果。

当前存储下，BenchmarkLepingPipeline 分别测 room_context_head、session_read 和 current_head_encode；host_snapshot／host_tick_idle 使用定向读取和已验证审计缓存。memory 的克隆成本不能代表 SQL 读取或真实文件写入，多房间竞争与冷审计也不能套用热命中耗时。历史测量保留当时实现范围，当前代码不会重现旧实现。
