# 专项验证指南

本文提供需独立环境或显式启用的操作步骤，不记录执行结果。日常门禁见[开发规范](../development.md)，验收目标见[矩阵](matrix.md)，结果写入[执行记录](../testing.md#执行记录)。

## 服务端与数据库

```sh
make test PACKAGES='./internal/... ./pkg/... ./cmd/...'
make test-race PACKAGES='./internal/... ./pkg/... ./cmd/...'
make vet PACKAGES='./internal/... ./pkg/... ./cmd/...'
```

后端、规则、审计及并发重构的历史执行结果统一见[测试记录](../testing.md#执行记录)，不把本文示例命令视为本次已执行。传输测试以 net.Pipe 执行 HTTP/WS 协议，不依赖开放监听端口；这不替代真实 TLS 及多客户端完整半庄联调。

数据库验证必须提供专用可清空数据库；测试会修改或清空测试库中的业务记录，不能指向实际业务数据库：

```sh
TEST_DATABASE_URL='postgres://user:password@127.0.0.1/mahjong_test?sslmode=disable' make test PACKAGES='./internal/backend -run TestPostgresRoundTrip -v'
```

未设置 TEST_DATABASE_URL 时该测试明确跳过；专项完成条件与发布事项见[后续计划](../roadmap.md)。

## 乐平完整场次浏览器验证

乐平完整 16／24 局浏览器长测默认跳过，需在独立服务显式执行；使用真实发牌及正常动作截止，可仅取消机器人的等待间隔。示例（服务使用独立空开发库或 memory，不与日常测试共用房间）：

```sh
BOT_DELAY=0s CONFIG=/tmp/mahjong-e2e.toml make run
# 另一终端，API_TARGET 指向上述服务：
LEPING_FULL_E2E=1 API_TARGET=http://127.0.0.1:27864 WEB_TEST_ARGS='leping-full.spec.ts --workers=2' make web-e2e
```

场景在听牌时打开“查看听牌”面板并勾选“自动和牌”，合法和牌窗口直接提交当前和牌动作；查看面板本身不启用自动操作。每个场景最多 90 分钟，验证逐局转账、全部 16／24 局、终局排名、承诺／审计及原房间回归；这是一名浏览器玩家与三名服务端机器人的测试，不替代四真人完整场次或容量验收。

浏览器回归使用 Vite 热更新服务时，不并行修改、格式化或构建同一 web 目录；先完成构建／格式检查再启动浏览器，以免开发刷新重置正在验证的交互状态。

## 明牌回放浏览器验证

普通浏览器回归含协议夹具的只读回放测试。真实历史验证使用独立 SQLite 夹具，按当前规则与确定性超时输入实际生成完整日麻半庄和乐平 24 局，再恢复为原绑定场次；不连接日常开发库。

```sh
REVIEW_E2E_DIRECTORY=/tmp/mahjong-review-fixtures GOCACHE=/tmp/mahjong-go-cache make test PACKAGES='./internal/backend -run=TestExportReviewBrowserFixture -count=1'
# 使用独立服务配置，sqlite_path 指向上面目录中的 review.sqlite
CONFIG=/tmp/mahjong-review-e2e.toml make run
REVIEW_REAL_E2E=1 API_TARGET=http://127.0.0.1:27864 WEB_PORT=27867 CHROMIUM_EXECUTABLE_PATH=/tmp/chromium WEB_TEST_ARGS='replay-real.spec.ts --workers=1' make web-e2e
```

导出仅在显式设置 REVIEW_E2E_DIRECTORY 时运行；默认跳过。它生成测试用户 user-0 的独立记录，确认目标是专用测试目录，不用于迁移或改写已有开发对局。真实浏览器验证跨页、首尾归约、四家手牌、玩家视角和只读操作，不代表逐帧人工审阅全部场次或容量验收。
