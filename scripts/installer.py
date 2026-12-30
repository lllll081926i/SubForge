"""用 Inno Setup 打包同一份便携版文件，安装模式不携带 portable.flag。"""
import os
from pathlib import Path
import subprocess
import tempfile
import zipfile

from portable import ARCH, ARCHIVE, CACHE, ROOT, SETUP, STEM, VERSION, check_architecture, sha


def run_silent(exe, *args):
    subprocess.run([exe, "/VERYSILENT", "/SUPPRESSMSGBOXES", "/NORESTART", *args],
                   check=True, timeout=600)


if sha(ARCHIVE) != ARCHIVE.with_suffix(".zip.sha256").read_text().split()[0]:
    raise ValueError("便携版校验失败")
work = Path(tempfile.mkdtemp(dir=CACHE, prefix="安装验证-"))
with zipfile.ZipFile(ARCHIVE) as bundle:
    bundle.extractall(work)
payload = work / "SubForge"
check_architecture(payload)
compiler = os.environ.get("ISCC", "ISCC.exe")
subprocess.run([compiler, "/Qp", f"/DVersion={VERSION}", f"/DTargetArch={ARCH}",
                f"/DPayload={payload}", f"/DOutputStem={STEM}", ROOT / "scripts/setup.iss"], check=True)
if not SETUP.is_file():
    raise FileNotFoundError(SETUP)

# 只在一次性的云端运行器中安装、核对并卸载。
if os.environ.get("GITHUB_ACTIONS") == "true" and os.environ.get("RUNNER_ENVIRONMENT") == "github-hosted":
    installed = work / "安装目录"
    run_silent(SETUP, f"/DIR={installed}", "/NOICONS")
    try:
        if (installed / "portable.flag").exists():
            raise ValueError("安装版包含便携模式标记")
        for path in payload.rglob("*"):
            if path.is_file() and path.name != "portable.flag":
                if sha(path) != sha(installed / path.relative_to(payload)):
                    raise ValueError("安装文件不匹配 " + path.name)
        print("安装位置、模式及所有安装文件校验通过", flush=True)
    finally:
        run_silent(installed / "unins000.exe")
    if (installed / "SubForge.exe").exists():
        raise ValueError("卸载失败")
    print("卸载通过", flush=True)
print(SETUP)
