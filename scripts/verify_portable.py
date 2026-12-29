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

root = Path(__file__).resolve().parents[1]
os.chdir(root)
archive = root / "dist/SubForge-Studio-windows-x64-portable.zip"
with archive.open("rb") as f:
    if hashlib.file_digest(f, "sha256").hexdigest() != archive.with_suffix(".zip.sha256").read_text().split()[0]:
        raise ValueError("ZIP 校验失败")
cache = root / ".local-build"
folder = Path(tempfile.mkdtemp(dir=cache, prefix="解压 验证-"))
with zipfile.ZipFile(archive) as bundle:
    if any(name.lower().endswith((".test.exe", "subforge-cli.exe")) for name in bundle.namelist()):
        raise ValueError("压缩包中存在额外程序")
    bundle.extractall(folder)
app = folder / "SubForge"
print(app, flush=True)
env = os.environ.copy()
env.update(PATH=str(Path(os.environ["SystemRoot"]) / "System32"), SUBFORGE_NATIVE="1",
           SUBFORGE_ES_WAV=str(cache / "es1.wav"))
env.pop("SUBFORGE_DATA_DIR", None)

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
time.sleep(2)
if not user.PostMessageW(windows[0], 0x10, 0, 0) or proc.wait(timeout=30) != 0:
    raise RuntimeError("窗口未正常关闭")
if not (app / "SubForgeData").is_dir():
    raise RuntimeError("未进入绿色模式")
print("桌面启动与退出通过", flush=True)

for package, tests in (("media", "TestPortableRender|TestPortableVideo"),
                       ("app", "TestPortableChangeVideo"),
                       ("lua", "TestRealLuaJIT|TestLuaJITLive|TestSelectedScriptAndGranularity"),
                       ("asr", "TestNativeQwen")):
    exe = app / (package + ".test.exe")
    subprocess.run(["go", "test", "-c", "-o", exe, "./internal/" + package], check=True)
    result = subprocess.run([exe, "-test.v", "-test.run=" + tests], env=env, cwd=app,
                            stdout=subprocess.PIPE, stderr=subprocess.STDOUT, timeout=150)
    print(result.stdout.decode("utf-8", errors="replace")[:1800], flush=True)
    if result.returncode or b"--- SKIP" in result.stdout or b"--- PASS" not in result.stdout:
        raise RuntimeError("运行库验证失败 " + package)
