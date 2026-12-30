"""从锁定的上游包创建Windows x64 或 ARM64 便携版。"""
import concurrent.futures
import hashlib
import json
import os
from pathlib import Path
import shutil
import subprocess
import time
import tarfile
import tempfile
import urllib.request
import zipfile

import pefile
import zstandard

ROOT = Path(__file__).resolve().parents[1]
CACHE = ROOT / ".local-build"
VERSION = "0.1.0"
GOARCH = subprocess.check_output(["go", "env", "GOARCH"], text=True).strip()
ARCH = {"amd64": "x64", "arm64": "arm64"}[GOARCH]
STEM = f"SubForge-Studio-v{VERSION}-windows-{ARCH}"
LOCK = ROOT / "scripts" / ("windows.lock.json" if ARCH == "x64" else "windows-arm64.lock.json")
ARCHIVE = ROOT / "dist" / (STEM + "-portable.zip")
SETUP = ROOT / "dist" / (STEM + "-setup.exe")
SOURCES = json.loads(LOCK.read_text("utf-8"))
MODEL = "qwen3-asr-0.6b-int8"


def sha(path):
    with path.open("rb") as f:
        return hashlib.file_digest(f, "sha256").hexdigest()


def fetch(name):
    item = SOURCES[name]
    target = CACHE / name
    if target.is_file() and sha(target) == item["sha256"]:
        return
    for attempt in range(4):
        try:
            with tempfile.NamedTemporaryFile(dir=CACHE, delete=False) as tmp:
                with urllib.request.urlopen(item["url"], timeout=180) as response:
                    shutil.copyfileobj(response, tmp, length=1 << 20)
            if sha(Path(tmp.name)) != item["sha256"]:
                raise ValueError("校验失败 " + name)
            os.replace(tmp.name, target)
            return
        except OSError:
            if attempt == 3:
                raise
            time.sleep(2 ** attempt)


def zstd_entries(stream):
    with zstandard.ZstdDecompressor().stream_reader(stream) as src:
        with tarfile.open(fileobj=src, mode="r|") as tar:
            for item in tar:
                if item.isfile():
                    yield item.name, tar.extractfile(item)


def copy(src, target):
    target.parent.mkdir(parents=True, exist_ok=True)
    with target.open("wb") as f:
        shutil.copyfileobj(src, f)


def dependencies(dest):
    libs = dest / "libs"
    licenses = dest / "licenses"
    libs.mkdir()
    licenses.mkdir()
    prefix = "ucrt64" if ARCH == "x64" else "clangarm64"
    shutil.copy(LOCK, licenses / "windows.lock.json")
    if ARCH == "x64":
        shutil.copy(CACHE / "vssrc.zip", licenses / "VSFilterMod-r5.2.6-source.zip")
    files = {}
    for name in SOURCES:
        path = CACHE / name
        if path.suffix in (".LICENSE", ".NOTICES"):
            shutil.copy(path, licenses)
        if name.endswith(".pkg.tar.zst"):
            with path.open("rb") as stream:
                for member, data in zstd_entries(stream):
                    if member.startswith(f"{prefix}/bin/") and member.endswith(".dll"):
                        files[Path(member).name.lower()] = (Path(member).name, data.read())
                    if member.startswith(f"{prefix}/share/licenses/"):
                        copy(data, licenses / member.split("licenses/", 1)[1])

    # 只携带两个入口实际导入的运行库。
    pending = ["libass-9.dll", next(n for n in files if "lua" in n)]
    seen = set()
    while pending:
        name = pending.pop()
        if name in seen:
            continue
        seen.add(name)
        original, data = files[name]
        (libs / original).write_bytes(data)
        with pefile.PE(data=data, fast_load=True) as pe:
            pe.parse_data_directories(directories=[pefile.DIRECTORY_ENTRY["IMAGE_DIRECTORY_ENTRY_IMPORT"]])
            for entry in pe.DIRECTORY_ENTRY_IMPORT:
                dep = entry.dll.decode().lower()
                if dep in files:
                    pending.append(dep)
                elif not dep.startswith(("api-", "ext-")) and not (Path(os.environ["SystemRoot"]) / "System32" / dep).exists():
                    raise ValueError("缺少依赖 " + dep)
    print(sorted(seen), flush=True)
    if ARCH == "x64":
        with zipfile.ZipFile(CACHE / "vs.zip") as vs:
            copy(vs.open("x64/VSFilterMod.dll"), dest / "csri/VSFilterMod.dll")
    with zipfile.ZipFile(CACHE / f"{ARCH}-ffmpeg.zip") as ff:
        for item in ff.namelist():
            name = Path(item).name
            if name in ("ffmpeg.exe", "ffprobe.exe"):
                copy(ff.open(item), libs / name)
            if name in ("LICENSE", "LICENSE.txt", "README.txt"):
                copy(ff.open(item), licenses / "FFmpeg" / name)
    with tarfile.open(CACHE / f"{ARCH}-sherpa.tar.bz2", "r|bz2") as tar:
        for item in tar:
            if item.name.endswith(("onnxruntime.dll", "onnxruntime_providers_shared.dll", "sherpa-onnx-c-api.dll")):
                copy(tar.extractfile(item), libs / Path(item.name).name)
    for name in ("ffmpeg.exe", "ffprobe.exe", "libass-9.dll", "lua51.dll", "sherpa-onnx-c-api.dll", "onnxruntime.dll"):
        if not (libs / name).is_file():
            raise FileNotFoundError(name)


def model(dest):
    allowed = {"conv_frontend.onnx", "encoder.int8.onnx", "decoder.int8.onnx", "tokenizer/vocab.json",
               "tokenizer/merges.txt", "tokenizer/tokenizer_config.json", "README.md"}
    with tarfile.open(CACHE / "qwen.tar.bz2", "r|bz2") as tar:
        for item in tar:
            name = item.name.partition("/")[2]
            if name in allowed and item.isfile():
                copy(tar.extractfile(item), dest / "models" / MODEL / name)
                allowed.remove(name)
            elif name == "test_wavs/es1.wav":
                copy(tar.extractfile(item), CACHE / "es1.wav")
    if allowed:
        raise ValueError(allowed)


def check_architecture(dest):
    expected = {"x64": 0x8664, "arm64": 0xAA64}[ARCH]
    binaries = [p for p in dest.rglob("*") if p.suffix.lower() in (".dll", ".exe")]
    if not (dest / "SubForge.exe").is_file() or not (dest / "licenses/FFmpeg/LICENSE.txt").is_file():
        raise ValueError("应用或许可材料缺失")
    for path in binaries:
        with pefile.PE(str(path), fast_load=True) as pe:
            if pe.FILE_HEADER.Machine != expected:
                raise ValueError(f"{path.name} 与 {ARCH} 不匹配")
    print(f"{ARCH} 架构校验通过，共 {len(binaries)} 个程序和动态库", flush=True)


def package(dest):
    exe = dest / "SubForge.exe"
    subprocess.run(["go", "build", "-trimpath", "-ldflags=-s -w -H windowsgui", "-o", exe, "./cmd/subforge"], check=True)
    (dest / "portable.flag").touch()
    for name in ("LICENSE", "README.md", "第三方组件.md"):
        shutil.copy(ROOT / name, dest)
    with (ROOT / "internal/ui/lucide/LICENSE").open("rb") as src:
        copy(src, dest / "licenses/Lucide/LICENSE")
    (dest / "scripts").mkdir(exist_ok=True)
    for path in (ROOT / "scripts").glob("*.lua"):
        shutil.copy(path, dest / "scripts")
    modules = subprocess.check_output(["go", "list", "-m", "-f", "{{.Path}}|{{.Dir}}", "all"], text=True, encoding="utf-8")
    for line in modules.splitlines()[1:]:
        name, folder = line.split("|")
        if folder:
            for path in Path(folder).glob("LICENSE*"):
                if path.is_file():
                    with path.open("rb") as src:
                        copy(src, dest / "licenses/go" / name / path.name)
    goroot = Path(subprocess.check_output(["go", "env", "GOROOT"], text=True).strip())
    shutil.copy(goroot / "LICENSE", dest / "licenses/go/LICENSE")
    dist = ROOT / "dist"
    dist.mkdir(exist_ok=True)
    check_architecture(dest)
    out = ARCHIVE
    with zipfile.ZipFile(out, "w", compression=zipfile.ZIP_DEFLATED, compresslevel=3) as bundle:
        for path in sorted(dest.rglob("*")):
            if path.is_file():
                bundle.write(path, Path("SubForge") / path.relative_to(dest))
    out.with_suffix(".zip.sha256").write_text(sha(out) + "  " + out.name + "\n", "ascii")
    print(out)


if __name__ == "__main__":
    os.chdir(ROOT)
    os.environ["CGO_ENABLED"] = "0"
    CACHE.mkdir(exist_ok=True)
    with concurrent.futures.ThreadPoolExecutor(5) as pool:
        list(pool.map(fetch, SOURCES))
    target = Path(tempfile.mkdtemp(prefix="stage-", dir=CACHE))
    print(target, flush=True)
    dependencies(target)
    model(target)
    os.environ["PATH"] = str(target / "libs") + os.pathsep + os.environ["PATH"]
    subprocess.run(["go", "test", "-count=1", "./..."], check=True)
    package(target)
