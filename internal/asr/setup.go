// SPDX-License-Identifier: GPL-3.0-or-later
package asr

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// ComponentStatus describes an optional native DLL, CLI tool, or local AI model weight bundle.
type ComponentStatus struct {
	Name        string `json:"name"`
	Category    string `json:"category"` // "media" | "renderer" | "scripting" | "asr"
	Installed   bool   `json:"installed"`
	FoundPath   string `json:"found_path,omitempty"`
	TargetPath  string `json:"target_path"`
	Fallback    string `json:"fallback"`
	DownloadURL string `json:"download_url"`
	Hint        string `json:"hint"`
}

// SetupReport summarizes local workspace directories and optional runtime components.
type SetupReport struct {
	BaseDir    string            `json:"base_dir"`
	OS         string            `json:"os"`
	Arch       string            `json:"arch"`
	Created    []string          `json:"created_dirs,omitempty"`
	Components []ComponentStatus `json:"components"`
}

// InspectAndInitRuntimeDirs checks all optional native runtimes (FFmpeg, VSFilterMod CSRI DLL,
// libass, LuaJIT, sherpa-onnx, and Qwen3-ASR-0.6B-INT8 weights). When createDirs is true, it
// creates the standard csri/, libs/, models/qwen3-asr-0.6b-int8/, and scripts/ folders.
func InspectAndInitRuntimeDirs(baseDir string, createDirs bool) SetupReport {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "."
	}
	rep := SetupReport{
		BaseDir: baseDir,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
	}

	dirs := []string{
		filepath.Join(baseDir, "csri"),
		filepath.Join(baseDir, "libs"),
		filepath.Join(baseDir, "models", "qwen3-asr-0.6b-int8"),
		filepath.Join(baseDir, "scripts"),
		filepath.Join(baseDir, "exports"),
	}
	if createDirs {
		for _, d := range dirs {
			if _, err := os.Stat(d); os.IsNotExist(err) {
				if err := os.MkdirAll(d, 0o755); err == nil {
					rep.Created = append(rep.Created, d)
				}
			}
		}
	}

	findFirst := func(candidates ...string) string {
		for _, c := range candidates {
			if c == "" {
				continue
			}
			if _, err := os.Stat(c); err == nil {
				return c
			}
		}
		return ""
	}
	findExec := func(names ...string) string {
		for _, n := range names {
			if p, err := exec.LookPath(n); err == nil {
				return p
			}
		}
		return ""
	}

	ffPath := findExec("ffmpeg", "ffmpeg.exe")
	if ffPath == "" {
		ffPath = findFirst(filepath.Join(baseDir, "ffmpeg.exe"), filepath.Join(baseDir, "libs", "ffmpeg.exe"))
	}
	modPath := findFirst(
		filepath.Join(baseDir, "csri", "VSFilterMod.dll"),
		filepath.Join(baseDir, "csri", "vsfiltermod.dll"),
		filepath.Join(baseDir, "libs", "VSFilterMod.dll"),
		filepath.Join(baseDir, "VSFilterMod.dll"),
	)
	libassPath := findFirst(
		filepath.Join(baseDir, "libs", "libass.dll"),
		filepath.Join(baseDir, "libass.dll"),
		"/usr/lib/x86_64-linux-gnu/libass.so.9",
		"/usr/lib/libass.so.9",
	)
	luaPath := findFirst(
		filepath.Join(baseDir, "libs", "lua51.dll"),
		filepath.Join(baseDir, "lua51.dll"),
		"/usr/lib/x86_64-linux-gnu/libluajit-5.1.so.2",
	)
	sherpaPath := findExec("sherpa-onnx-offline", "sherpa-onnx-offline.exe")
	if sherpaPath == "" {
		sherpaPath = findFirst(
			filepath.Join(baseDir, "libs", "sherpa-onnx-c-api.dll"),
			filepath.Join(baseDir, "libs", "sherpa-onnx-offline.exe"),
		)
	}
	qwenModelDir := filepath.Join(baseDir, "models", "qwen3-asr-0.6b-int8")
	qwenPath := findFirst(
		filepath.Join(qwenModelDir, "encoder.int8.onnx"),
		filepath.Join(qwenModelDir, "model.int8.onnx"),
		filepath.Join(qwenModelDir, "tokens.txt"),
	)

	rep.Components = []ComponentStatus{
		{
			Name:        "FFmpeg / FFprobe (硬件视频解码 + 音频抽轨)",
			Category:    "media",
			Installed:   ffPath != "",
			FoundPath:   ffPath,
			TargetPath:  filepath.Join(baseDir, "ffmpeg.exe (或加入 PATH)"),
			Fallback:    "内置 Demo 合成片源（打开本地 MKV/MP4 需要 ffmpeg）",
			DownloadURL: "https://www.gyan.dev/ffmpeg/builds/",
			Hint:        "下载 ffmpeg-release-essentials.zip 并将 ffmpeg.exe / ffprobe.exe 放入程序目录或系统 PATH",
		},
		{
			Name:        "VSFilterMod CSRI DLL (外置高阶 Mod 渲染桥接)",
			Category:    "renderer",
			Installed:   modPath != "",
			FoundPath:   modPath,
			TargetPath:  filepath.Join(baseDir, "csri", "VSFilterMod.dll"),
			Fallback:    "已启用 SubForge 内置纯 Go TrueType + VSFilterMod 渲染引擎（免 DLL 可直接导出 .sup）",
			DownloadURL: "https://github.com/sorayuki/VSFilterMod/releases",
			Hint:        "可选：放入 64 位 VSFilterMod.dll 至 csri/ 目录后自动通过 purego CSRI ABI 接管渲染",
		},
		{
			Name:        "libass 原生动态库 (标准 ASSv4+ 像素级渲染)",
			Category:    "renderer",
			Installed:   libassPath != "",
			FoundPath:   libassPath,
			TargetPath:  filepath.Join(baseDir, "libs", "libass.dll"),
			Fallback:    "已启用 SubForge 内置纯 Go TrueType + 描边/阴影/模糊光栅化器",
			DownloadURL: "https://github.com/libass/libass/releases",
			Hint:        "可选：放入 64 位 libass.dll 至 libs/ 目录用于极致复杂 \\p 矢量绘图渲染",
		},
		{
			Name:        "LuaJIT 2.1 (Aegisub Automation 4 原生加速)",
			Category:    "scripting",
			Installed:   luaPath != "",
			FoundPath:   luaPath,
			TargetPath:  filepath.Join(baseDir, "libs", "lua51.dll"),
			Fallback:    "已内置纯 Go Automation 4 / karaskel / Yutils 引擎",
			DownloadURL: "https://luajit.org/download.html",
			Hint:        "可选：放入 64 位 lua51.dll 至 libs/ 目录以启用原生 LuaJIT 加速",
		},
		{
			Name:        "sherpa-onnx / ONNX Runtime (DirectML / CUDA)",
			Category:    "asr",
			Installed:   sherpaPath != "",
			FoundPath:   sherpaPath,
			TargetPath:  filepath.Join(baseDir, "libs", "sherpa-onnx-offline.exe"),
			Fallback:    "支持直连本地 Qwen3-ASR / vLLM / Ollama OpenAI-Compatible HTTP 端点",
			DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases",
			Hint:        "可选：下载 sherpa-onnx Windows x64 DirectML/CUDA 版放入 libs/ 目录",
		},
		{
			Name:        "Qwen3-ASR-0.6B INT8 本地模型权重",
			Category:    "asr",
			Installed:   qwenPath != "",
			FoundPath:   qwenPath,
			TargetPath:  qwenModelDir,
			Fallback:    "在 ASR 面板填入本地 OpenAI 兼容语音服务地址（如 vLLM / whisper.cpp server）即可直接识别",
			DownloadURL: "https://huggingface.co/Qwen/Qwen3-ASR-0.6B",
			Hint:        "将 Qwen3-ASR-0.6B ONNX INT8 权重（encoder/decoder/tokens.txt）放入 models/qwen3-asr-0.6b-int8/",
		},
	}
	return rep
}

// FormatText returns a clean human-readable report for CLI output.
func (r SetupReport) FormatText() string {
	var b strings.Builder
	fmt.Fprintf(&b, "SubForge Runtime & Model Setup (%s/%s) — BaseDir: %s\n", r.OS, r.Arch, r.BaseDir)
	if len(r.Created) > 0 {
		fmt.Fprintf(&b, "Initialized directories: %s\n", strings.Join(r.Created, ", "))
	}
	b.WriteString("\nComponents:\n")
	for _, c := range r.Components {
		mark := "[OPTIONAL]"
		loc := c.TargetPath
		if c.Installed {
			mark = "[READY]   "
			loc = c.FoundPath
		}
		fmt.Fprintf(&b, "  %s %s\n", mark, c.Name)
		fmt.Fprintf(&b, "             Path    : %s\n", loc)
		fmt.Fprintf(&b, "             Fallback: %s\n", c.Fallback)
		if !c.Installed {
			fmt.Fprintf(&b, "             Source  : %s\n", c.DownloadURL)
			fmt.Fprintf(&b, "             Hint    : %s\n", c.Hint)
		}
	}
	return b.String()
}
