// SPDX-License-Identifier: GPL-3.0-or-later
package asr

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/subforge/subforge/internal/media"
)

type SherpaNativeABI struct {
	lib                 media.LibraryHandle
	fnGetVersionStr     func() *byte
	fnCreate            func(*offlineConfig) uintptr
	fnCreateStream      func(recognizer uintptr) uintptr
	fnDestroyStream     func(stream uintptr)
	fnAcceptWaveform    func(stream uintptr, sampleRate int32, samples *float32, n int32)
	fnDecodeStream      func(recognizer uintptr, stream uintptr)
	fnGetResultAsJson   func(stream uintptr) *byte
	fnDestroyResultJson func(ptr *byte)
	fnDestroyRecognizer func(recognizer uintptr)
	Version             string
	Ready               bool
}

// ProbeSherpaNativeABI attempts to bind sherpa-onnx-c-api.dll / libsherpa-onnx-c-api.so via purego.
func ProbeSherpaNativeABI() *SherpaNativeABI {
	lib, err := media.OpenLibrary("sherpa-onnx-c-api.dll", "libsherpa-onnx-c-api.so")
	if err != nil {
		return nil
	}
	abi := &SherpaNativeABI{lib: lib}
	reg := func(fptr any, name string) bool {
		sym, serr := lib.Sym(name)
		if serr != nil {
			return false
		}
		purego.RegisterFunc(fptr, sym)
		return true
	}
	if reg(&abi.fnGetVersionStr, "SherpaOnnxGetVersionStr") {
		if ptr := abi.fnGetVersionStr(); ptr != nil {
			abi.Version = readCString(ptr)
		}
	}
	ok1 := reg(&abi.fnCreateStream, "SherpaOnnxCreateOfflineStream")
	ok2 := reg(&abi.fnDestroyStream, "SherpaOnnxDestroyOfflineStream")
	ok3 := reg(&abi.fnAcceptWaveform, "SherpaOnnxAcceptWaveformOffline")
	ok4 := reg(&abi.fnDecodeStream, "SherpaOnnxDecodeOfflineStream")
	ok5 := reg(&abi.fnGetResultAsJson, "SherpaOnnxGetOfflineStreamResultAsJson")
	ok6 := reg(&abi.fnDestroyResultJson, "SherpaOnnxDestroyOfflineStreamResultJson")
	ok7 := reg(&abi.fnDestroyRecognizer, "SherpaOnnxDestroyOfflineRecognizer")
	abi.Ready = reg(&abi.fnCreate, "SherpaOnnxCreateOfflineRecognizer") && ok1 && ok2 && ok3 && ok4 && ok5 && ok6 && ok7
	return abi
}

func (a *SherpaNativeABI) Close() error {
	if a != nil && a.lib != nil {
		return a.lib.Close()
	}
	return nil
}

func readCString(ptr *byte) string {
	if ptr == nil {
		return ""
	}
	for n := 0; n < 16<<20; n++ {
		if *(*byte)(unsafe.Add(unsafe.Pointer(ptr), n)) == 0 {
			return string(unsafe.Slice(ptr, n))
		}
	}
	return ""
}

// 固定为 sherpa-onnx v2.0.4 c-api.h 的 x64 SherpaOnnxOfflineRecognizerConfig。
// 跳过其他模型的字段，保持零初始化。Qwen 配置位于 416，解码方法位于 544。
type offlineConfig struct {
	sampleRate, featureDim                int32
	_                                     [104]byte
	threads                               int32
	_                                     int32
	provider                              *byte
	_                                     [288]byte
	frontend, encoder, decoder, tokenizer *byte
	maxTotal, maxNew                      int32
	temperature, topP                     float32
	seed                                  int32
	_                                     int32
	hotwords                              *byte
	_                                     [64]byte
	method                                *byte
	_                                     [88]byte
}

func (e *Engine) recognize(ctx context.Context, pcm []float32, sr int, opt TranscribeOptions, progress func(string, float64)) ([]TranscriptSegment, error) {
	if sr != 16000 {
		return nil, fmt.Errorf("离线模型需要 16 kHz 单声道音频")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	total := int64(len(pcm)) * 1000 / int64(sr)
	ranges := [][2]int64{{0, total}}
	if opt.EnableVAD {
		ranges = DetectSpeechSegments(pcm, sr)
	}
	if len(ranges) == 0 || total == 0 {
		return nil, nil
	}
	root := filepath.Join(e.modelsDir, opt.ModelID)
	if opt.ModelID != localID || !modelReady(root) {
		return nil, fmt.Errorf("未找到完整的离线模型 %s，请解压完整绿色版或填写语音服务地址", opt.ModelID)
	}
	abi := ProbeSherpaNativeABI()
	if abi == nil {
		return nil, fmt.Errorf("无法加载 sherpa-onnx 运行库")
	}
	defer abi.Close()
	if !abi.Ready || strings.TrimPrefix(abi.Version, "v") != "2.0.4" || unsafe.Sizeof(offlineConfig{}) != 640 {
		return nil, fmt.Errorf("需要 sherpa-onnx 2.0.4 x64，当前 %q", abi.Version)
	}
	cstr := func(s string) *byte { return &[]byte(s + "\x00")[0] }
	file := func(s string) *byte { return cstr(filepath.Join(root, s)) }
	cfg := &offlineConfig{sampleRate: 16000, featureDim: 128, threads: int32(max(1, min(8, opt.Config.NumThreads))), provider: cstr("cpu"), method: cstr("greedy_search"),
		frontend: file(modelFiles[0]), encoder: file(modelFiles[1]), decoder: file(modelFiles[2]), tokenizer: file("tokenizer"), maxTotal: 1024, maxNew: 256, topP: 1, hotwords: cstr(opt.Prompt)}
	if progress != nil {
		progress("加载 Qwen3-ASR · CPU", 0.02)
	}
	r := abi.fnCreate(cfg)
	if r == 0 {
		return nil, fmt.Errorf("无法初始化 Qwen3-ASR，请检查模型和可用内存")
	}
	defer func() { abi.fnDestroyRecognizer(r); runtime.KeepAlive(cfg) }()
	decode := func(samples []float32) (string, error) {
		stream := abi.fnCreateStream(r)
		if stream == 0 {
			return "", fmt.Errorf("创建识别流失败")
		}
		defer abi.fnDestroyStream(stream)
		abi.fnAcceptWaveform(stream, int32(sr), &samples[0], int32(len(samples)))
		abi.fnDecodeStream(r, stream)
		ptr := abi.fnGetResultAsJson(stream)
		if ptr == nil {
			return "", fmt.Errorf("未返回识别结果")
		}
		defer abi.fnDestroyResultJson(ptr)
		var result struct{ Text string }
		if err := json.Unmarshal([]byte(readCString(ptr)), &result); err != nil {
			return "", err
		}
		return strings.TrimSpace(result.Text), nil
	}
	var out []TranscriptSegment
	for _, rg := range ranges {
		for start := rg[0]; start < rg[1]; {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			end := min(start+30000, rg[1])
			text, err := decode(pcm[start*16 : end*16])
			if err != nil {
				return nil, err
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if text != "" {
				out = append(out, TranscriptSegment{StartMS: start, EndMS: end, Text: text})
			}
			if progress != nil {
				progress("离线识别 · Qwen3-ASR", 0.05+0.94*float64(end)/float64(total))
			}
			start = end
		}
	}
	return out, nil
}
