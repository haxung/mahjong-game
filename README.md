# 竹间牌话 v1.0.0

由客户端、服务端和规则引擎层组成的在线麻将框架，已实现现代四人日麻和乐平麻将。两种玩法共用房间、匹配、存储、恢复与审计能力，均已接入 React 客户端及机器人练习。

客户端负责交互和展示，服务端负责在线业务与可靠执行，规则引擎负责玩法裁决。当前客户端独立构建，服务端和规则引擎运行在同一 Go 进程内；职责及依赖关系见[项目架构](docs/architecture.md)。

## 本地启动

Linux 上准备 Bash、setsid、GNU Make、Go 和 Node/npm，在仓库根目录一起启动前后端：

```sh
./build.sh
```

本机访问 `http://127.0.0.1:5173`，局域网设备访问 `http://本机局域网IP:5173`，按 Ctrl+C 一起停止。脚本会构建后端，并在缺少前端依赖时安装；`./test.sh` 运行 Go 测试。工具版本、配置和参数见[运行指南](docs/operations.md)，分开启动及局域网接入见[客户端说明](docs/client.md#本地启动)。

容器方式运行前后端可执行 `make compose-up`，然后访问 `http://127.0.0.1:8080`；详细配置见[运行指南](docs/operations.md#docker-镜像与-compose)。

## 项目资料

- [文档索引](docs/README.md)：阅读路径、主题入口及文档职责。
- [功能状态](docs/features.md)：已实现能力、玩法接入和实现边界。
- [后续计划](docs/roadmap.md)：待实现、待验收及暂缓事项。
- [开发约定](AGENTS.md)与[开发规范](docs/development.md)：改动约束、工具和检查流程。
- [测试策略](docs/testing.md)：验证分层、验收矩阵及历史执行记录入口。

这是项目首次正式版本，版本与升级边界见[版本策略](docs/versions.md)。已实现能力、实际测试证据和生产部署待办分别维护在上述文档中。

## 许可证

项目原创代码、文档及未另行标注授权的原创素材由 haxung 和贡献者以 [GNU Affero General Public License v3.0（AGPL-3.0-only）](LICENSE) 发布。版权归相应贡献者所有，软件按许可证条款提供，无担保。第三方代码、素材及另行标注许可的文件适用其各自的许可，详见[许可说明](licenses/README.md)。
