# SubForge Studio

面向 Windows x64 的字幕工作台。支持打轴、ASS 排版、母版校验、批量导出和本地语音识别。

[![构建](https://github.com/lllll081926i/SubForge/actions/workflows/windows-release.yml/badge.svg)](https://github.com/lllll081926i/SubForge/actions/workflows/windows-release.yml)

SubForge Studio 采用绿色版交付。界面保持轻量，字幕编辑、视频预览、音频波形和母版输出集中在一个工作台中。

## 界面预览

| 浅色工作台 | 深色工作台 |
| --- | --- |
| ![浅色工作台](docs/screenshots/light.png) | ![深色工作台](docs/screenshots/dark.png) |

| ASS 排版与字体检查 | 母版校验与输出 |
| --- | --- |
| ![ASS 排版](docs/screenshots/typeset.png) | ![母版校验](docs/screenshots/mastering.png) |

## 已实现的工作流

- ASS 未修改保存时保留原始 BOM、换行、注释、未知区段和附件内容。编辑后使用规范化 ASS 输出，并保留已识别的未知区段。
- 批量导出支持保存、加载和覆盖命名输出方案。方案只保存导出选择，不包含用户字幕内容。
- 批量任务显示当前文件、完成状态、失败状态和取消结果。取消会等待正在写入的文件收尾。
- 字体健康检查显示字体覆盖率、缺失字形和字体文件缺失情况，并支持打包字体。
- 浅色、深色、跟随系统三态外观和常用模式单击循环切换。

## 绿色版

完整解压 ZIP 到可写目录。双击 SubForge.exe。保留同级的 portable.flag、libs、csri、models 和 scripts。保持目录结构即可移动应用。程序无需安装、注册滤镜或单独配置系统 PATH。绿色包的 `libs/` 已包含 FFmpeg 和 FFprobe，视频读取、解码和音轨抽取优先使用包内版本。

- 首次启动使用浅色。点击右下角的外观图标，按「浅色 → 深色 → 跟随系统 → 浅色」切换。太阳、月亮和显示器分别代表这三种外观。重启或恢复默认布局后保留选择。
- 左上角显示当前字幕名。长文件名保留开头和结尾，悬停可查看全名。文件名前的圆点表示有未保存的更改。
- 拖动标题栏空白处移动窗口。双击空白处可最大化或还原。右上角依次为最小化、最大化或还原、关闭。
- 顶栏中间的工具随工作区切换。打轴时，点击「视频」旁的图标切换 SDR、HDR10、HLG。点击「音频」旁的图标切换波形与语谱、仅波形、仅语谱。悬停可查看当前状态和下一项。
- 点击磁铁图标开关吸附。点击画面下方的取景框和明暗图标开关安全框和 HDR 转 SDR 预览。点击编辑区的麦克风图标调整音节。面板较窄时也可在「视频」或「音频」菜单中找到对应开关。
- 缩窄窗口后，在「工具」中使用撤销、重做和导入。排版时，打开「画布」选择工具。制作母版时，点击顶栏的规格名称切换 Scenarist、兼容优先、蓝光 SUP 和 4K SUP。
- 将视频和字幕拖入窗口。程序先显示首帧，再在后台读取时间码和音轨。将鼠标停在「视频」上可查看片源信息。帧率显示「估算」时，精确时间码还不可用。打开失败时仍保留当前视频。
- 电脑无需预装 FFmpeg。解压到 D 盘就使用 D 盘绿色包里的工具。运行时不会下载或安装 FFmpeg，也不会修改系统 PATH。缺少组件时，重新解压原绿色包中的 `libs/` 目录。
- 程序按顺序查找 FFmpeg 和 FFprobe，先查程序旁的 `libs/`，再查程序所在目录、`SUBFORGE_FFMPEG_DIR` 指定的绝对路径和系统 PATH。
- 按 Ctrl+O 打开字幕。按 Ctrl+Shift+O 打开视频。按 Ctrl+S 保存工程。按 Ctrl+Shift+A 另存 ASS。新建、粘贴和非 ASS 导入使用独立保存路径。
- 按 Ctrl+1 至 Ctrl+4 切换工作区。按 Ctrl+K 搜索命令。按 F1 查看快捷键。按 Ctrl+Shift+E 批量导出。
- 字幕列表默认只显示正文。点击列表右上角的标签图标查看 ASS 标签。点击旁边的多轨图标切换视图。Q 和 W 试听起点前后，E 和 R 试听终点前后。右键选择「试听本行」可播放整句。
- 按 Ctrl+I 调整字幕时间。选择毫秒或帧，输入偏移量，再选择提前或延后。在底部状态栏调整字幕亮度或双语样式。点击渲染图标切换内置渲染、libass 和可用的 VSFilterMod。
- 点击左上角的字幕名，选择「恢复上次自动保存」。程序将布局、最近文件和自动快照写入 SubForgeData。迁移前备份此目录和用户字幕。工程引用的本机字体需另行安装或按许可嵌入 ASS。
- 使用音轨对轴前，先打开目标视频，再选择字幕对应的原片音轨。程序在正负 2 秒内寻找整体偏移。不同剪辑版本需手动复核。
- 在转写页留空语音服务地址，使用随包 Qwen3-ASR 0.6B INT8 和 CPU。识别结果可以在写入前校对。说话人和字级时间为声学估算。停止转写后会丢弃未完成结果，正在运行的模型分段会在计算结束后释放。模型需要额外内存。
- 在转写页点击「连接设置」可以配置 AI 服务和 MCP。仅在需要外部服务时填写兼容语音接口或图文模型地址。服务会收到相应的音频、文本或视频帧。MCP 默认关闭。手动启动后，本机客户端可通过 HTTP 访问 http://127.0.0.1:7410/mcp 并编辑工程。
- 将 Automation 4 脚本放入 scripts 后重启。检查脚本内容后再授予信任。点击「应用方式」右侧的按钮切换按音节、逐字或整行。脚本宿主实现部分 Automation 4 接口。MoonScript 须先编译为 Lua。
- 使用母版页生成 SUP、PES 和 MUI。程序会重新编码当前工程。校验失败时停止写入。内置校验仅覆盖已实现的 PGS 结构、时间与缓冲区约束。正式交付前请在目标制版系统复核。

## 构建

使用 Windows x64、Go 1.27.3 和 Python 3.12。Go 版本以 go.mod 为准。首次构建需要下载工具链、模块、运行库和模型。用户运行绿色版无需 Go 或 Python。

在项目根目录执行以下 PowerShell 命令。

~~~powershell
python -m pip install -r scripts/requirements.txt
python scripts/portable.py
python scripts/verify_portable.py
~~~

构建脚本校验 scripts/windows.lock.json 的 SHA-256，按 PE 导入表收集 DLL，执行全部 Go 测试并生成 dist 下的 ZIP 和校验文件。构建缓存保留在 .local-build。验证脚本另行解压 ZIP，在精简 PATH 下验证 GUI、媒体工具、字幕渲染、脚本和离线转写。构建脚本不发布外部版本。

界面使用内嵌的 Lucide SVG 图标。程序图标采用同一套图标的 captions，图标库版本及许可见《第三方组件》。

单独开发时执行 go build ./... 和 go vet ./...。媒体集成测试需要 FFmpeg 与 FFprobe。应用图标资源由 go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico cmd/subforge/icon.ico -o cmd/subforge/icon_windows_amd64.syso 生成。

## 许可

SubForge 使用 GPL-3.0-or-later。第三方组件来源见《第三方组件》。本地构建未签名。
