# 音材来源与许可

初次整理日期为 2026-11-08，最近来源核对日期为 2026-12-20。当前共 35 个音频文件，包括 32 个上游文件及 3 个原创合成动作短音，许可记录均为 CC0 1.0。可商用、修改和随游戏分发，无需另行申请授权或强制署名；仍自愿保留作者及来源。这里的“免授权”指无需单独申请，不表示没有许可依据，也不保证上传者的权利声明绝对无误。

已接入客户端 BGM、桌面动作、界面提示和结算音效，具体触发及恢复边界见[客户端说明](../../../docs/client.md#声音)。已验证本地 Chromium 播放；未完成人工听感、BGM 循环接缝及移动端兼容验收。文件名表示建议用途，不是已确定的最终音效。

## 试听与清单

从仓库根目录运行 `make web-dev`，访问开发站点的 `/audio/index.html`，例如 <http://127.0.0.1:5173/audio/index.html>。独立页面使用原生播放器，无自动播放、外部运行时资源或新增 npm 依赖；切换素材暂停上一项，页面进入后台暂停播放。也可直接用本地播放器打开音频。

[manifest.json](manifest.json) 使用项目清单版本 `v1.0.0`，是逐文件权威清单：记录建议用途、作者、来源页、实际下载 URL、下载日期、来源页与源包 SHA-256、原包路径、输出文件 SHA-256／大小／时长、原始编码及加工方法。OGG 保持上游文件字节不变；Shop Theme 使用作者发布包中的普通版 MP3 和 OGG，原样收录。其他上游 MP3 由 FFmpeg/libmp3lame 以 128 kbit/s 转码并移除元数据。未裁剪、调音量、混音或修改循环点；播放器试听音量不改变文件。

## 来源与许可

| 包 | 作者 | 实际来源页 | 收录 |
| --- | --- | --- | --- |
| Casino Audio 1.1 | Kenney Vleugels | [作者发布页](https://opengameart.org/content/54-casino-sound-effects-cards-dice-chips) | 摸牌 2、出牌 3、副露 1、骰子 1 |
| Interface Sounds 1.0 | Kenney | [作者发布页](https://opengameart.org/content/interface-sounds) | 选牌、点击、确认、失败、轮到自己 |
| Short jingles | Kenney Vleugels | [作者发布页](https://opengameart.org/content/85-short-music-jingles) | 和牌、流局、整场结束短音各 1 |
| Shop Theme（Buy Something!） | Cleyton Kauffman | [作者发布页](https://opengameart.org/content/shop-theme) | 当前 BGM，轻快 Bossa Nova 普通版 |

四个作者页均实际下载并核对许可字段为 CC0，链接指向 CC0 1.0。Kenney 主站下载返回 403，因此采用作者在 OpenGameArt 发布的包，不声称与当前主站包完全相同。源包不整包入库，只收录所选音频及原始许可，避免将未用资源随静态站点发布。

包内原始许可：[Casino](licenses/casino.txt)、[Interface](licenses/interface.txt)、[Jingles](licenses/jingles.txt)。Jingles 原许可将素材称为 graphics，保持上游原文；其作者音频发布页另明确标注 CC0。Shop Theme 的许可依据为 2026-11-20 下载时作者页的 CC0 字段，清单保存了来源页、下载 URL 及源包 SHA-256。2026-12-20 复核时作者页无法重新访问，未取得独立原页快照。Kenney 的三个素材包也可通过其官网核对许可：[Casino Audio](https://kenney.nl/assets/casino-audio)、[Interface Sounds](https://kenney.nl/assets/interface-sounds)、[Music Jingles](https://kenney.nl/assets/music-jingles)。完整 [CC0 1.0 法律文本](licenses/CC0-1.0.txt) 从 [Creative Commons](https://creativecommons.org/publicdomain/zero/1.0/legalcode.txt) 保存。

CC0 不要求署名，但不覆盖第三方可能拥有的人格权、隐私权或商标权，不暗示作者为本游戏背书。未收录游戏提取音频、商业歌曲、来源不明的采样或非商业限定素材。

## 使用边界与缺口

- 摸牌、出牌和副露候选是筹码操作／落桌／碰撞声，非真实麻将录音；需试听确认是否适合长期重复。
- 和牌、流局与终局是非人声短音乐，已绑定和牌、流局及整场结束，听感仍待确认。Shop Theme 作者标注可循环，游戏内循环仍待验收。
- 当前版本暂不提供 34 种牌名及吃、碰、杠、立直、自摸、荣和／和等人声，已记入[暂缓待办](../../../docs/roadmap.md#人声麻将语音待办暂缓)。
- 客户端已实现 BGM／音效分路音量、用户交互解锁、权威状态触发、重复快照去重、重连不补播及隐藏信息保护；不改变通信协议或规则内核。

## 验证范围

本次核验源 ZIP 完整性、包内许可、四个作者页的 CC0 标注；对全部 OGG／MP3 执行 FFmpeg 完整解码并用 FFprobe 读取时长和编码。清单文件校验及构建检查的实际执行结果见 [测试记录](../../../docs/testing/records/2026-11.md)。音频可解码不等于听感或浏览器播放验收通过。2026-12-20 再次核对当前清单的全部 35 个文件的字节数与 SHA-256，一致。


## 当前出牌绑定

实战和回放统一使用 `sfx/tile-discard-3.mp3`（厚重落牌），不再按弃牌数量轮换候选；原始来源仍为 Casino 包的 `Audio/chip-lay-3.ogg`。其他出牌候选保留在音材库供独立试听，不参与当前游戏播放。素材字节、许可及校验和未改变，摸牌音效保持原设置。


## 动作提示音

吃、碰、杠使用项目原创的数学合成非人声短音，分别为上行双音、同音双击与低音上行三连；和牌沿用原有 win 短音。新增 MP3 通过 `make web-audio-calls` 生成，并同步 manifest.json 中的字节数和 SHA-256。生成脚本为 tools/audio/calls.py，使用 Python 3 标准库和 FFmpeg/libmp3lame，无第三方采样或运行时依赖；再生成可能因 FFmpeg 编码器版本而改变字节。项目将这三项原创音频以 CC0 1.0 提供，与原有素材许可一致。运行时无需 FFmpeg。此为提示音，不是中文语音喊牌。
