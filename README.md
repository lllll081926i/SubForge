# SubForge Studio

面向 Windows x64 的字幕工作台。支持打轴、ASS 排版、母版校验、批量导出和本地语音识别。

## 绿色版

完整解压 ZIP 到可写目录。双击 SubForge.exe。保留同级的 portable.flag、libs、csri、models 和 scripts。保持目录结构即可移动应用。程序无需安装、注册滤镜或单独配置系统 PATH。

- 拖动标题栏空白处移动窗口。双击空白处可最大化或还原。右上角依次为最小化、最大化或还原、关闭。
- 顶栏中间的工具随工作区切换。打轴时，打开「视频」调整画面比例、亮度和安全框。打开「音频」切换波形与语谱、分段试听或调整音节。播放时间显示在画面下方。
- 缩窄窗口后，在「工具」中使用撤销、重做和导入。排版时，打开「画布」选择工具。制作母版时，在顶栏选择输出规格。
- 将视频和字幕拖入窗口。启动时的山湖画面、波形和字幕属于示例工程。真实解码失败时程序报告错误。
- 按 Ctrl+O 打开字幕。按 Ctrl+Shift+O 打开视频。按 Ctrl+S 保存工程。按 Ctrl+Shift+A 另存 ASS。新建、粘贴和非 ASS 导入使用独立保存路径。
- 按 Ctrl+1 至 Ctrl+4 切换工作区。按 Ctrl+K 搜索命令。按 F1 查看快捷键。按 Ctrl+Shift+E 批量导出。
- 字幕列表默认只显示正文。打开「显示标签」查看 ASS 标签。Q 和 W 试听起点前后，E 和 R 试听终点前后。右键选择「试听本行」可播放整句。
- 按 Ctrl+I 调整字幕时间。选择毫秒或帧，输入偏移量，再选择提前或延后。底部状态栏可以切换字幕亮度、双语样式和渲染方式。
- 点击标题栏的文件名，选择「恢复上次自动保存」。程序将布局、最近文件和自动快照写入 SubForgeData。迁移前备份此目录和用户字幕。工程引用的本机字体需另行安装或按许可嵌入 ASS。
- 使用音轨对轴前，先打开目标视频，再选择字幕对应的原片音轨。程序在正负 2 秒内寻找整体偏移。不同剪辑版本需手动复核。
- 在转写页留空语音服务地址，使用随包 Qwen3-ASR 0.6B INT8 和 CPU。识别结果可以在写入前校对。说话人和字级时间为声学估算。停止转写后会丢弃未完成结果，正在运行的模型分段会在计算结束后释放。模型需要额外内存。
- 在转写页点击「连接设置」可以配置 AI 服务和 MCP。仅在需要外部服务时填写兼容语音接口或图文模型地址。服务会收到相应的音频、文本或视频帧。MCP 默认关闭。手动启动后，本机客户端可通过 HTTP 访问 http://127.0.0.1:7410/mcp 并编辑工程。
- 将 Automation 4 脚本放入 scripts 后重启。检查脚本内容后再授予信任。脚本宿主实现部分 Automation 4 接口。MoonScript 须先编译为 Lua。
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

单独开发时执行 go build ./... 和 go vet ./...。媒体集成测试需要 FFmpeg 与 FFprobe。应用图标资源由 go run github.com/akavel/rsrc@v0.10.2 -arch amd64 -ico cmd/subforge/icon.ico -o cmd/subforge/icon_windows_amd64.syso 生成。

## 许可

SubForge 使用 GPL-3.0-or-later。第三方组件来源见《第三方组件》。本地构建未签名。
