# 项目许可证、第三方通知及素材来源

项目原创代码、文档及未另行标注授权的原创素材采用 [AGPL-3.0-only](../LICENSE)，版权归 haxung 和相应贡献者所有，见[项目版权声明](PROJECT-NOTICE.txt)。第三方组件及另行标注许可的素材按各自的许可分发。竹间牌话随发布产物提供项目许可证、第三方版权声明、许可及适用的 NOTICE／PATENTS 文件。

| 组成 | 来源及许可文件 |
| --- | --- |
| Go 服务端依赖 | [GO-DEPENDENCIES.txt](GO-DEPENDENCIES.txt)，按根 go.mod 的直接和间接依赖版本收录上游许可原文 |
| Go 标准库及运行时 | [GO-STDLIB.txt](GO-STDLIB.txt)，固定发行工具链 Go 1.26.10 的上游许可及标准库内独立许可组件 |
| HTML5 客户端 | [THIRD-PARTY.txt](../web/public/licenses/THIRD-PARTY.txt)，React、ReactDOM、Scheduler 及 Vite 注入的运行时代码 |
| 麻将牌素材 | [来源及许可](../web/public/tiles/SOURCE.md) |
| 音乐和音效 | [来源及许可](../web/public/audio/SOURCE.md) · [逐文件清单](../web/public/audio/manifest.json) |

`make build` 在 `bin/licenses/` 附带项目许可证及服务端通知，`make install` 将其安装到 `PREFIX/share/mahjong-server/licenses/`。`make web-build` 将客户端通知及素材说明复制到静态产物，界面页脚提供访问入口。容器镜像将服务端通知放在 `/usr/local/share/mahjong-server/licenses/`，并保留 Debian 系统包自身的版权说明（`/usr/share/doc/`）。对外分发完整镜像时，应另行核对基础镜像及系统软件的许可与对应源码提供义务。

更新 Go 模块、Go 工具链或前端运行时依赖时，应核对锁定版本及对应上游文本，并同步修改上述许可文件。开发和测试工具未列入运行时通知，其依赖许可由对应上游分发包和锁文件管理。

## 对应源码

项目源码仓库为 [haxung/mahjong-game](https://github.com/haxung/mahjong-game)。向用户分发二进制或修改后通过网络提供服务时，按 AGPL-3.0 第 6 节和第 13 节的适用条款提供对应源码，包含实际运行版本的源文件、构建及安装脚本。部署前确认公开的源码入口可取得与实际构建对应的版本，包含未提交的修改时先保存到相应源码版本。

客户端页脚提供许可证和源码入口。构建时可通过 `VITE_SOURCE_URL` 指定实际发布版本的可访问源码仓库或源码归档 URL，默认指向本项目 GitHub 仓库；容器构建可使用 `DOCKER_BUILD_FLAGS=--build-arg=VITE_SOURCE_URL=... make docker-build`。公开发行时也可从对应提交生成源码归档，例如 `git archive --format=tar.gz --prefix=mahjong-game/ -o /tmp/mahjong-game-source.tar.gz HEAD`，并在提供二进制或服务的位置提供该归档。
