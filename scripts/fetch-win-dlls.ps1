# SPDX-License-Identifier: GPL-3.0-or-later
# SubForge Studio — Windows x64 Optional Native Runtime DLL Helper
# SubForge compiles with CGO_ENABLED=0 and runs out-of-the-box with built-in Go fallbacks.
# Drop optional Windows x64 DLLs into ./libs/ to unlock hardware/native acceleration:
#   - libass-9.dll (or ass.dll)        : Pixel-accurate ASS vector rasterizer
#   - lua51.dll                        : LuaJIT 2.1 Automation 4 runtime
#   - sherpa-onnx-c-api.dll + onnxruntime.dll (DirectML/CUDA) : Fast local ASR (SenseVoice / Paraformer / Parakeet)
#   - whisper.dll                      : whisper.cpp Vulkan/CUDA local ASR
#   - ffmpeg.exe / ffprobe.exe         : Video frame decode & 16kHz PCM audio extraction

param(
    [string]$OutDir = ".\libs"
)

New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

$Manifest = @(
    @{ Name = "libass";      File = "libass-9.dll";           Source = "https://github.com/libass/libass/releases" },
    @{ Name = "LuaJIT 2.1";  File = "lua51.dll";              Source = "https://github.com/LuaJIT/LuaJIT" },
    @{ Name = "sherpa-onnx"; File = "sherpa-onnx-c-api.dll";  Source = "https://github.com/k2-fsa/sherpa-onnx/releases (win-x64-directml-shared, runs Qwen3-ASR-0.6B/1.7B & ForcedAligner)" },
    @{ Name = "qwen-asr";    File = "qwen-asr.dll";           Source = "https://github.com/antirez/qwen-asr (optional native C/ONNX Qwen3-ASR 0.6B/1.7B accelerator)" },
    @{ Name = "whisper.cpp"; File = "whisper.dll";            Source = "https://github.com/ggml-org/whisper.cpp/releases" },
    @{ Name = "FFmpeg";      File = "ffmpeg.exe";             Source = "https://www.gyan.dev/ffmpeg/builds/" }
)

Write-Host "=== SubForge Windows x64 Optional DLL Check ($OutDir) ===" -ForegroundColor Cyan
foreach ($item in $Manifest) {
    $path = Join-Path $OutDir $item.File
    if (Test-Path $path) {
        Write-Host "[OK]      $($item.Name.PadRight(12)) -> $path" -ForegroundColor Green
    } else {
        Write-Host "[MISSING] $($item.Name.PadRight(12)) -> Place $($item.File) from $($item.Source)" -ForegroundColor Yellow
    }
}
Write-Host "`nTip: Run 'subforge-cli.exe doctor' to verify purego dynamic loading." -ForegroundColor Gray
