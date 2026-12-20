# 开发规范

本文定义日常开发流程、工具入口和检查要求；必须遵守的仓库约束见[AGENTS.md](../AGENTS.md)，文档职责见[索引](README.md#文档职责)。

## 工作方式

1. 阅读 README、三层架构及相关契约和测试，明确改动属于客户端、服务端还是规则引擎层；涉及玩法时再核对对应规则。
2. 先完善有歧义的规则契约，再实现最小完整变更。
3. 按行为变化补充能验证业务结果的测试，执行与改动相关的检查；纯文档变更检查内容、链接和格式。
4. 清理本次范围内冗余内容，同步文档并检查链接。
5. 交付说明标明改动、验证结果和剩余限制，不把规划写成完成。

新增依赖必须说明用途及替代方案，锁定版本；运行时依赖和工具链变化时同步核对[第三方许可证](../licenses/README.md)。Go 最低版本及建议工具链以根 [go.mod](../go.mod) 的 go／toolchain 为准，CI 以[工作流](../.github/workflows/check.yml)为准；开发与 CI 保持同一补丁版本，升级时同步两处，不使用 latest。优先标准库；禁止为简单规则引入通用脚本引擎或复杂框架。

## 代码与注释

- 命名表达业务语义，房间、场次、单局和响应窗口不可混用。麻将中文名称统一遵守[术语表](terminology.md)。
- 客户端负责交互和展示，以服务端可见快照及合法选项为准；玩法展示适配不替代权威裁决。
- 后端业务仅依赖 internal/storage.Store，禁止在业务代码导入数据库驱动或按数据库类型分支；数据库 SQL 与连接留在适配器，具体实现由 cmd/server 装配。
- 后端不得按 ruleset_id、动作名称或役种增加玩法分支；规则交互遵循 engine-api.md。
- 规则核心使用显式输入和返回值，错误不得吞掉；业务错误与基础设施错误分开。
- 规则计分不用浮点；集合遍历顺序不能影响裁决、回放或最优结果。
- 注释只保留必要的规则出处、业务原因、并发约束及安全边界；优先重命名或拆分复杂代码。
- 不写逐行翻译式注释，不保留废弃实现、重复说明和无追踪上下文的 TODO。
- 公共接口说明应包含单位、所有权和必要前置条件；精简不能损害契约。

## Go 工具与静态检查

内置工具使用 Go 自带的 gofmt、go vet、go test；静态检查与导入整理统一使用 [.golangci.yml](../.golangci.yml)。golangci-lint 固定版本由 [独立工具模块](../tools/golangci-lint/go.mod) 管理，使用 Go 的 tool 指令，不使用旧式 tools.go 空导入。工具不进入业务依赖，也不为此添加 go.work。

选择 golangci-lint 是为了统一运行错误检查和静态分析，避免分别安装多个工具。官方首选预编译二进制；本项目为统一 go tool 入口选择隔离模块的源码构建方式，参见[安装说明](https://golangci-lint.run/docs/welcome/install/local/)。编译工具所用的 Go 版本必须支持业务模块的 Go 版本。暂不引入生成器、mock 框架或单独的 staticcheck 安装，实际需要时再评估。

工具模块已有锁定依赖和 go.sum，可在依赖齐备的环境执行检查。首次准备或升级依赖时，从仓库根目录执行 `make tools` 并提交工具 go.mod/go.sum；该命令只准备依赖，不代表 lint 或测试通过。受限环境可将 GOCACHE 和 GOLANGCI_LINT_CACHE 指向可写临时目录。

### 动作音材生成

`make web-audio-calls` 使用 Python 3 标准库和 FFmpeg/libmp3lame 重新生成吃、碰、杠的原创非人声 MP3，并更新音材清单的字节数与 SHA-256。仅有意修改音材时运行，日常构建和客户端播放不依赖这些生成工具。来源与许可见 [音材说明](../web/public/audio/SOURCE.md#动作提示音)。

### 统一命令入口

便捷脚本 `./test.sh` 转发到 `make test`，`./build.sh` 调用 `make build` 后同时启动后端和前端开发服务；用法见[运行指南](operations.md#本机构建与安装)。

使用 [Makefile](../Makefile)，命令从仓库根目录执行，要求安装 GNU Make 和 Go。默认 `make` 只打印帮助，不执行检查或下载依赖。工具命令使用 -modfile 选择隔离模块依赖，工作目录保留在业务模块；所有目标关闭工作区模式。

| 命令 | 行为 |
| --- | --- |
| `make build` / `make install` | 构建 bin/mahjong-server／安装至 PREFIX/bin，详见[运行指南](operations.md) |
| `make run` | 使用 config.example.toml 启动开发服务 |
| `make docker-build` / `make compose-up` / `make compose-down` | 容器构建及开发栈启停 |
| `make deploy-check` | 检查启动脚本语法及 Compose 配置；不构建或启动容器 |
| `make deps` | 整理业务模块依赖 |
| `make tools` | 整理工具模块依赖，需要网络，会更新工具 go.mod/go.sum |
| `make fmt` | 按 gofmt/goimports 整理源码及导入，会修改文件 |
| `make fmt-check` | 只输出格式差异；有差异或工具失败时返回非零 |
| `make lint` | 运行固定集合的静态检查，包含架构约束 |
| `make vet` | 单独运行 go vet，日常 lint 已包含 govet |
| `make test` | 运行 Go 测试 |
| `make test-race` | 使用竞态检测运行 Go 测试；每包默认超时 20m，可用 RACE_TIMEOUT 覆盖，需相应平台及 C 工具链支持 |
| `make pprof PROFILE=/tmp/profile.cpu` | 使用 Go pprof 查看采样，PPROF_ARGS 默认 -top，可设为 -top -cum 或 -alloc_space |
| `make manifest` | 有意更新规则实现摘要；先评估版本及开发数据影响，不以重生成绕过检查 |
| `make manifest-check` | 验证规则实现源码与已保存摘要一致 |
| `make check` | 顺序执行 manifest-check、fmt-check、lint、test，任一步失败即停止 |

`GO` 可指定 Go 可执行程序；`PACKAGES` 可缩小 lint、vet、test、test-race 的包范围，例如 `make test PACKAGES=./rules/riichi`。格式检查和格式化始终针对业务模块，`check` 先检查规则清单再执行格式、lint、测试，不包含竞态、长时间模糊或外部服务专项验收。普通测试中的外部服务跳过不计为集成验证通过。

### 依赖与 API 约束

检查集合显式启用 errcheck、govet、ineffassign、staticcheck、unused、nolintlint、depguard 和 forbidigo；不随工具默认集合漂移，不开启全部检查器。格式规则使用 gofmt 与 goimports，本模块导入单独分组。

- depguard 对 `rules/**/*.go`（含测试）采用允许列表并优先应用禁止项（original 模式）：只允许标准库、`mahjong/rules/` 和精确的 `mahjong/pkg/engineapi` 契约包；禁止 net、database、os、syscall、unsafe 及随机源包。因而后端、传输层、平台 SDK 和第三方包不得直接进入规则内核。规则计算所需随机材料由宿主显式提供，不在规则中创建随机源。
- forbidigo 只约束 `rules/`（含测试和示例），禁止 `time.Now/Since/Until` 与 Sleep、After、AfterFunc、NewTimer、NewTicker、Tick。启用类型分析以识别导入别名；允许 time.Duration 等纯数据类型，宿主及适配器可以使用实际时钟和调度器。
- 上述检查约束直接导入与指定 API，不能证明传递依赖、输入所有权或回放确定性，仍须代码审查及确定性测试。移动规则目录或更名模块时同步调整匹配范围。

配置字段参考[golangci-lint 官方说明](https://golangci-lint.run/docs/linters/configuration/)。不得通过全局排除业务目录或测试文件掩盖问题；forbidigo 对规则目录以外的范围排除是因为时钟调度属于宿主职责。局部误报用具体检查器的 nolint，并解释无法采用常规写法的原因。新检查器和工具升级单独评审，说明收益及新增诊断，不顺带大规模修复。

### 约束验收

以下是工具约束的专项验收目标，实际执行见[测试记录](testing.md#执行记录)：规则文件导入 net/http、database/sql、后端包或第三方包应失败；正常纯计算标准库和 engineapi 导入应通过；规则文件通过别名调用 time.Now 或使用定时器应失败，使用 time.Duration 应通过；宿主使用时钟应通过。Makefile 需确认默认目标只显示帮助、格式差异返回非零、check 在首个失败后停止。验收临时违规样例不得保留在生产源码中。

### 工具与清单维护

工具升级使用明确版本的 `GOWORK=off go -C tools/golangci-lint get -tool github.com/golangci/golangci-lint/v2/cmd/golangci-lint@vX.Y.Z`，随后整理工具模块并提交 go.mod/go.sum。业务模块依赖使用根 go.mod/go.sum 管理，两者不混用；不得手写或伪造校验和。

规则实现摘要分别覆盖 `rules/riichi`、`rules/leping` 各自包本层非测试 Go 源码，以及共享 `rules/tiles`、`pkg/engineapi`（排除生成清单和子目录）。`cmd/rulemanifest` 分别生成及校验当前包的 manifest_gen.go。开发期版本保留与开发库重建遵循根目录 AGENTS.md，具体版本和发布后的兼容边界见[版本策略](versions.md)。先评估实现身份和数据影响，再有意运行 `make manifest`，不能重生成以掩盖意外规则变更。单纯重建服务不改变摘要。

## 测试与检查

验证时机遵守 [AGENTS.md 的分阶段原则](../AGENTS.md#验证与交付)。下表列出各类改动完成时的检查要求；开发迭代按影响范围选择定向检查，跨模块集成覆盖相关链路，需求完成或版本冻结时执行全量门禁。不因表中列出完整命令而在每次修改后重复运行。

| 改动范围 | 检查要求 |
| --- | --- |
| Go 实现 | 格式、静态检查及相关包测试；完整门禁使用 `make check` |
| 房间并发或连接 | 在相关检查基础上，对受影响包执行 `make test-race` |
| 规则核心 | 迭代时验证相关牌例及不变量，完成时执行对应玩法完整回归及确定性／编码／归约验证；按版本策略检查清单 |
| 前端 | `make web-fmt-check`、`make web-check`、`make web-build`；影响交互或同步时执行浏览器回归 |
| 数据库、完整场次或历史回放专项 | 按[专项指南](testing/integration.md)使用独立环境，明确跳过项 |
| 纯文档 | 检查事实、职责、一致性、本地路径、标题锚点及 Markdown 格式；无需业务测试 |
| 纯注释 | 核对准确性、必要性及格式，通常无需业务测试；位于规则摘要范围内时同步检查源码清单 |

测试方法见[测试策略](testing.md)，目标见[验收矩阵](testing/matrix.md)，实际结果按月份写入[执行记录](testing.md#执行记录)。用户明确暂缓校验时列出未执行项。CI 的命令以工作流为准，远端执行验收由[后续计划](roadmap.md)跟踪。

## 文档维护

按[文档职责](README.md#文档职责)维护对应事实，不在入口、约束和计划中复制详细契约。

| 变化 | 更新位置 |
| --- | --- |
| 新增、删除或完成能力 | 功能状态及对应契约；完成条件满足后移出后续计划 |
| 职责、依赖、模块装配 | 架构；接口变化同时更新相应契约 |
| HTTP/WS、字段、错误及权限 | API、通信协议或相应业务契约 |
| 玩法、计分、规则默认值 | 对应玩法规则、引擎契约、版本及回归用例 |
| 执行身份、编码、存储或兼容 | 版本策略及对应引擎／存储／数据库契约 |
| 工具、检查或开发步骤 | 本文；专项环境步骤进入验证指南，强制约束变化才更新 AGENTS.md |
| 新执行测试或性能采样 | 当月执行记录；矩阵只维护目标，性能指南只维护方法 |

## 每次交付检查

- [ ] 行为符合固定版本规则和本次范围。
- [ ] 相关用例已补齐并说明实际执行结果。
- [ ] 注释精简且保留必要原因与契约。
- [ ] 涉及范围无死代码、重复逻辑、过期说明或冗余信息。
- [ ] 行为、接口、配置和测试文档已同步；无需修改时说明原因。
- [ ] 无凭据、隐藏牌信息或临时产物进入日志和提交。

版本绑定、升级边界及清单维护见 [versions.md](versions.md)，并发边界见 [concurrency.md](concurrency.md)。

## 前端开发

Node/npm 依赖与 Go 模块独立。安装、开发、构建、类型检查及测试统一使用根 Makefile 的 `web-deps`、`web-dev`、`web-build`、`web-fmt`、`web-fmt-check`、`web-check`、`web-browser` 和 `web-e2e`，详见[客户端说明](client.md)。更新依赖需提交精确版本和锁文件；类型和动作映射依当前 API，不复制后端裁决规则。检查要求见[测试与检查](#测试与检查)；浏览器失败项可通过 `WEB_TEST_ARGS='-g 场景名称' make web-e2e` 定向复查。

浏览器服务使用 Vite 热更新时，不并行修改、格式化或构建同一 web 目录；先完成源码检查，再启动浏览器回归。完整乐平场次和历史回放步骤见[专项验证指南](testing/integration.md)，基准及采样步骤见[性能验证指南](testing/performance.md)。
