"""解压交付 ZIP 并验证运行库与桌面应用。"""
import ctypes
from ctypes import wintypes
import hashlib
import os
from pathlib import Path
import subprocess
import tempfile
import time
import zipfile

from portable import ARCHIVE, check_architecture

root = Path(__file__).resolve().parents[1]
os.chdir(root)
archive = ARCHIVE
with archive.open("rb") as f:
    if hashlib.file_digest(f, "sha256").hexdigest() != archive.with_suffix(".zip.sha256").read_text().split()[0]:
        raise ValueError("ZIP 校验失败")
cache = root / ".local-build"
folder = Path(tempfile.mkdtemp(dir=cache, prefix="解压 验证-"))
with zipfile.ZipFile(archive) as bundle:
    if any(name.lower().endswith((".test.exe", "subforge-cli.exe")) for name in bundle.namelist()):
        raise ValueError("压缩包中存在额外程序")
    if bundle.read("SubForge/licenses/Lucide/LICENSE") != (root / "internal/ui/lucide/LICENSE").read_bytes():
        raise ValueError("图标许可与源码不一致")
    bundle.extractall(folder)
app = folder / "SubForge"
check_architecture(app)
print(app, flush=True)
env = os.environ.copy()
env.update(PATH=str(Path(os.environ["SystemRoot"]) / "System32"), SUBFORGE_NATIVE="1",
           SUBFORGE_ES_WAV=str(cache / "es1.wav"))
env.pop("SUBFORGE_DATA_DIR", None)
env.pop("SUBFORGE_FFMPEG_DIR", None)
for tool in ("ffmpeg.exe", "ffprobe.exe"):
    if not (app / "libs" / tool).is_file():
        raise RuntimeError("绿色包缺少 " + tool)

# 无桌面会话的运行器验证解包结果、原生组件及 MyGo 工作流。本地另测真实窗口。
if not (app / "portable.flag").is_file():
    raise ValueError("便携模式标记缺失")
if os.environ.get("GITHUB_ACTIONS") != "true":
    # 从其他工作目录启动，等待真实顶层窗口，再发出正常关闭请求。
    user = ctypes.WinDLL("user32")
    callback = ctypes.WINFUNCTYPE(wintypes.BOOL, wintypes.HWND, wintypes.LPARAM)
    user.EnumWindows.argtypes = [callback, wintypes.LPARAM]
    user.GetWindowThreadProcessId.argtypes = [wintypes.HWND, ctypes.POINTER(wintypes.DWORD)]
    user.GetWindowTextW.argtypes = [wintypes.HWND, wintypes.LPWSTR, ctypes.c_int]
    user.PostMessageW.argtypes = [wintypes.HWND, wintypes.UINT, wintypes.WPARAM, wintypes.LPARAM]
    windows = []
    proc = subprocess.Popen([app / "SubForge.exe"], cwd=folder, env=env)


    @callback
    def visit(hwnd, _):
        pid = wintypes.DWORD()
        user.GetWindowThreadProcessId(hwnd, ctypes.byref(pid))
        if pid.value == proc.pid:
            title = ctypes.create_unicode_buffer(512)
            user.GetWindowTextW(hwnd, title, len(title))
            if "SubForge Studio" in title.value:
                windows.append(hwnd)
        return True


    for _ in range(300):
        user.EnumWindows(visit, 0)
        if windows or proc.poll() is not None:
            break
        time.sleep(0.1)
    if not windows:
        raise RuntimeError(f"未检测到窗口，进程退出码 {proc.poll()}")
    # 只向本次启动的应用发送鼠标事件，不移动系统指针。
    hwnd = windows[0]
    user.FindWindowExW.argtypes = [wintypes.HWND, wintypes.HWND, wintypes.LPCWSTR, wintypes.LPCWSTR]
    user.FindWindowExW.restype = wintypes.HWND
    user.GetClientRect.argtypes = [wintypes.HWND, ctypes.POINTER(wintypes.RECT)]
    user.GetDpiForWindow.argtypes = [wintypes.HWND]
    user.IsZoomed.argtypes = [wintypes.HWND]
    user.IsIconic.argtypes = [wintypes.HWND]
    user.ShowWindowAsync.argtypes = [wintypes.HWND, ctypes.c_int]
    user.SetThreadDpiAwarenessContext.argtypes = [ctypes.c_void_p]
    user.SetThreadDpiAwarenessContext(ctypes.c_void_p(-4))


    def wait_window(condition, message):
        for _ in range(100):
            if condition():
                time.sleep(0.35)
                return
            time.sleep(0.05)
        raise RuntimeError(message)


    def click_caption(offset):
        surface = user.FindWindowExW(hwnd, None, "MyGoSurface", None)
        rect = wintypes.RECT()
        if not surface or not user.GetClientRect(surface, ctypes.byref(rect)):
            raise RuntimeError("未找到应用绘制的标题栏")
        scale = user.GetDpiForWindow(hwnd) / 96
        point = (round(24 * scale) << 16) | (rect.right - round(offset * scale))
        for message, keys in ((0x200, 0), (0x201, 1), (0x202, 0)):
            if not user.PostMessageW(surface, message, keys, point):
                raise RuntimeError("标题栏点击失败")
            time.sleep(0.08)


    try:
        time.sleep(2)
        if user.IsZoomed(hwnd):
            user.ShowWindowAsync(hwnd, 9)
            wait_window(lambda: not user.IsZoomed(hwnd), "未恢复窗口")
        click_caption(72)
        wait_window(lambda: user.IsZoomed(hwnd), "最大化按钮未生效")
        click_caption(72)
        wait_window(lambda: not user.IsZoomed(hwnd), "还原按钮未生效")
        click_caption(120)
        wait_window(lambda: user.IsIconic(hwnd), "最小化按钮未生效")
        user.ShowWindowAsync(hwnd, 9)
        wait_window(lambda: not user.IsIconic(hwnd), "未从最小化恢复")
        click_caption(24)
        if proc.wait(timeout=15) != 0:
            raise RuntimeError("关闭按钮未正常退出")
        print("自绘标题栏最大化、还原、最小化和关闭通过", flush=True)
    finally:
        if proc.poll() is None:
            user.PostMessageW(hwnd, 0x10, 0, 0)
    if not (app / "SubForgeData").is_dir():
        raise RuntimeError("未进入绿色模式")
    print("桌面启动与退出通过", flush=True)

for package, tests in (("media", "TestPortableRender|TestPortableVideo|TestIndexedSeekMatchesStream|TestPortableSUPCanvasIsolation"),
                       ("app", "TestPortableChangeVideo|TestProgressiveVideoDrop"),
                       ("lua", "TestRealLuaJIT|TestLuaJITLive|TestSelectedScriptAndGranularity"),
                       ("asr", "TestNativeQwen")):
    exe = app / (package + ".test.exe")
    subprocess.run(["go", "test", "-c", "-o", exe, "./internal/" + package], check=True)
    result = subprocess.run([exe, "-test.v", "-test.run=" + tests], env=env, cwd=app,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=300)
    print(result.stdout.decode("utf-8", errors="replace")[:1800], flush=True)
    if result.returncode or b"--- SKIP" in result.stdout or b"--- PASS" not in result.stdout:
        raise RuntimeError("运行库验证失败 " + package)
