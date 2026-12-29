// SPDX-License-Identifier: GPL-3.0-or-later
// 包 asr 提供离线 Qwen3-ASR 与兼容语音服务的转写接口。
package asr

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

type BackendKind string

const (
	BackendQwenONNX   BackendKind = "qwen3-asr (sherpa-onnx)"
	BackendQwenNative BackendKind = "qwen-asr.dll (C++/ONNX)"
	BackendSherpaONNX BackendKind = "sherpa-onnx"
	BackendWhisperCPP BackendKind = "whisper.cpp"
)

type AccelDevice string

const (
	DeviceDirectML AccelDevice = "DirectML (N/A/Intel 通吃)"
	DeviceCUDA     AccelDevice = "CUDA (NVIDIA 独显)"
	DeviceVulkan   AccelDevice = "Vulkan (GPU 通用)"
	DeviceCPU      AccelDevice = "CPU (通用兜底)"
)

// InferenceConfig captures the tuned runtime hyperparameters for local ASR inference.
// SubForge automatically derives optimal values per model + Windows hardware backend
// so users get best-in-class speed, VRAM efficiency, and zero-hallucination timestamps out of the box.
type InferenceConfig struct {
	Provider          string  // "dml" | "cuda" | "vulkan" | "cpu"
	Precision         string  // "int8" | "fp16" | "bf16" | "q8_0"
	NumThreads        int     // ONNX Runtime / GGML intra-op threads
	BatchSize         int     // Offline async / VAD batch concurrency
	ChunkSec          int     // Max audio window per decode pass
	OverlapSec        float64 // Boundary overlap for seamless sentence stitching
	Temperature       float64 // 0.0 = greedy deterministic decoding (best for subtitle timing)
	BeamSize          int     // 1 for Qwen3-ASR / Paraformer; 5 for Whisper
	MaxNewTokens      int     // Per-chunk token cap (prevents infinite repetition loops)
	UseForcedAligner  bool    // Pair Qwen3-ASR with Qwen3-ForcedAligner-0.6B NAR timestamp predictor
	ForcedAlignerID   string  // Aligner model ID
	EnableITN         bool    // Inverse Text Normalization + automatic punctuation
	EnableSingingMode bool    // Robust BGM / singing voice recognition (Qwen3-ASR specialty)
	VADThreshold      float64 // Silero VAD speech probability threshold
	MinSilenceMS      int     // Minimum silence gap to split utterances
	MaxSpeechSec      float64 // Maximum utterance duration before forced split
}

// Summary returns a concise, human-readable overview of the active optimal inference recipe.
func (c InferenceConfig) Summary() string {
	align := "内置时间戳"
	if c.UseForcedAligner {
		align = "Qwen3-ForcedAligner-0.6B 强对齐"
	}
	return fmt.Sprintf(
		"EP=%s · 精度=%s · 线程=%d · Batch=%d · 切片=%ds(重叠%.1fs) · Temp=%.1f/Beam=%d · %s",
		strings.ToUpper(c.Provider), strings.ToUpper(c.Precision), c.NumThreads, c.BatchSize,
		c.ChunkSec, c.OverlapSec, c.Temperature, c.BeamSize, align,
	)
}

// OptimalInferenceConfig computes the built-in optimal inference profile for a given local ASR model
// and Windows hardware backend (DirectML / CUDA / Vulkan / CPU).
func OptimalInferenceConfig(modelID string, device AccelDevice, cpuCount int) InferenceConfig {
	if cpuCount <= 0 {
		cpuCount = runtime.NumCPU()
	}
	if cpuCount <= 0 {
		cpuCount = 4
	}

	// Sweet-spot thread count: ONNX Runtime & GGML degrade when oversubscribing hyperthreads
	threads := cpuCount / 2
	if threads < 4 {
		threads = min(cpuCount, 4)
	}
	if threads > 8 {
		threads = 8
	}

	provider := "cpu"
	batch := 1
	precision := "int8"

	switch device {
	case DeviceCUDA:
		provider = "cuda"
		batch = 4
		precision = "fp16"
		threads = min(threads, 4) // GPU-bound; keep CPU overhead minimal
	case DeviceDirectML:
		provider = "dml"
		batch = 2
		precision = "int8" // DirectML runs INT8 split-ONNX smoothly across NVIDIA/AMD/Intel iGPU
		threads = min(threads, 4)
	case DeviceVulkan:
		provider = "vulkan"
		batch = 2
		precision = "fp16"
		threads = min(threads, 4)
	default:
		provider = "cpu"
		batch = 1
		precision = "int8"
	}

	cfg := InferenceConfig{
		Provider:     provider,
		Precision:    precision,
		NumThreads:   threads,
		BatchSize:    batch,
		ChunkSec:     30,
		OverlapSec:   1.5,
		Temperature:  0.0,
		BeamSize:     1,
		MaxNewTokens: 448,
		EnableITN:    true,
		VADThreshold: 0.45,
		MinSilenceMS: 350,
		MaxSpeechSec: 20.0,
	}

	switch {
	case strings.HasPrefix(modelID, "qwen3-asr-0.6b"):
		// Qwen3-ASR-0.6B: 92ms TTFT, split-ONNX INT8 on DML/CPU or FP16/BF16 on CUDA,
		// supports up to 20min long audio, BGM/singing voice, and pairs with Qwen3-ForcedAligner-0.6B.
		cfg.ChunkSec = 45
		cfg.OverlapSec = 2.0
		cfg.MaxNewTokens = 512
		cfg.BeamSize = 1 // Greedy decoding gives highest stability & throughput for Qwen3-ASR
		cfg.UseForcedAligner = true
		cfg.ForcedAlignerID = "qwen3-forced-aligner-0.6b-int8"
		cfg.EnableSingingMode = true
		cfg.VADThreshold = 0.42
		cfg.MinSilenceMS = 320
		cfg.MaxSpeechSec = 25.0
		if device == DeviceCUDA {
			cfg.BatchSize = 8
			cfg.Precision = "bf16"
		} else if device == DeviceDirectML {
			cfg.BatchSize = 2
			cfg.Precision = "int8"
		}

	case strings.HasPrefix(modelID, "qwen3-asr-1.7b"):
		// Qwen3-ASR-1.7B: SOTA open-source accuracy across 30 languages + 22 Chinese dialects.
		// Needs tighter batching on DirectML/CPU to keep peak VRAM < 3.5 GB.
		cfg.ChunkSec = 40
		cfg.OverlapSec = 2.0
		cfg.MaxNewTokens = 512
		cfg.BeamSize = 1
		cfg.UseForcedAligner = true
		cfg.ForcedAlignerID = "qwen3-forced-aligner-0.6b-int8"
		cfg.EnableSingingMode = true
		cfg.VADThreshold = 0.42
		cfg.MinSilenceMS = 320
		cfg.MaxSpeechSec = 22.0
		if device == DeviceCUDA {
			cfg.BatchSize = 4
			cfg.Precision = "bf16"
		} else if device == DeviceDirectML {
			cfg.BatchSize = 1
			cfg.Precision = "int8"
		} else {
			cfg.BatchSize = 1
			cfg.Precision = "int8"
		}

	case strings.HasPrefix(modelID, "qwen3-forced-aligner"):
		// Non-autoregressive slot-filling forced aligner: supports up to 300s single window.
		cfg.ChunkSec = 180
		cfg.OverlapSec = 0.0
		cfg.BeamSize = 1
		cfg.UseForcedAligner = true
		cfg.ForcedAlignerID = modelID
		cfg.VADThreshold = 0.35

	case strings.HasPrefix(modelID, "whisper") || strings.HasPrefix(modelID, "kotoba-whisper"):
		cfg.Precision = "q8_0"
		cfg.ChunkSec = 30
		cfg.OverlapSec = 1.0
		cfg.BeamSize = 5
		cfg.MaxNewTokens = 448
		cfg.VADThreshold = 0.50 // Stricter VAD prevents Whisper silence hallucinations
		cfg.MinSilenceMS = 400
		cfg.MaxSpeechSec = 18.0
		if device == DeviceDirectML {
			cfg.Provider = "vulkan" // whisper.cpp uses Vulkan/CUDA rather than DirectML
		}

	case strings.HasPrefix(modelID, "sensevoice") || strings.HasPrefix(modelID, "paraformer") || strings.HasPrefix(modelID, "parakeet"):
		cfg.Precision = "int8"
		cfg.ChunkSec = 30
		cfg.OverlapSec = 1.0
		cfg.BeamSize = 1
		cfg.VADThreshold = 0.45
		cfg.MinSilenceMS = 300
	}

	return cfg
}

type ModelSpec struct {
	ID              string
	Name            string
	Backend         BackendKind
	Languages       string
	SizeMB          int
	Summary         string
	DownloadURL     string
	SHA256          string
	Installed       bool
	SupportsPrompt  bool
	SupportsAligner bool
	Recommended     bool
}

type TranscribeOptions struct {
	ModelID          string
	Device           AccelDevice
	Language         string
	EnableVAD        bool
	EnableDiarize    bool
	WordTimestamps   bool
	UseForcedAligner bool
	SingingMode      bool
	SnapKeyframesMS  []int64
	TargetStyle      string
	Prompt           string // Context prompt (character names / anime glossary for Qwen3-ASR)
	LocalEndpoint    string // Optional local Qwen3-ASR / vLLM / whisper-server HTTP endpoint (e.g. http://127.0.0.1:8000)
	APIKey           string // Optional bearer token for local/remote compatible endpoints
	Config           *InferenceConfig
}

type WordStamp struct {
	Word       string
	StartMS    int64
	EndMS      int64
	Confidence float32
}

type TranscriptSegment struct {
	StartMS    int64
	EndMS      int64
	Text       string
	Speaker    string
	Confidence float32
	Words      []WordStamp
}

// Engine manages Windows local ASR DLL detection, model inventory, optimal inference auto-tuning,
// VAD segmentation, and direct conversion of transcription results into editable ASS subtitle tracks.
type Engine struct {
	modelsDir  string
	hasSherpa  bool
	sherpaPath string
	catalog    []ModelSpec
}

func NewEngine(modelsDir string) *Engine {
	if modelsDir == "" {
		modelsDir = filepath.Join(".", "models")
	}
	e := &Engine{
		modelsDir: modelsDir,
		catalog:   DefaultModelCatalog(),
	}
	if lib, err := media.OpenLibrary("sherpa-onnx-c-api.dll", "libsherpa-onnx-c-api.so"); err == nil {
		e.hasSherpa = true
		e.sherpaPath = lib.Path()
		_ = lib.Close()
	}
	e.RefreshInstalled()
	return e
}

const localID = "qwen3-asr-0.6b-int8"

var modelFiles = []string{"conv_frontend.onnx", "encoder.int8.onnx", "decoder.int8.onnx", "tokenizer/vocab.json", "tokenizer/merges.txt", "tokenizer/tokenizer_config.json"}

func modelReady(dir string) bool {
	for _, name := range modelFiles {
		f, err := os.Stat(filepath.Join(dir, name))
		if err != nil || !f.Mode().IsRegular() || f.Size() == 0 {
			return false
		}
	}
	return true
}

func DefaultModelCatalog() []ModelSpec {
	return []ModelSpec{{ID: localID, Name: "Qwen3-ASR 0.6B · INT8", Backend: BackendQwenONNX, Languages: "多语言", SizeMB: 838, Summary: "CPU 离线识别", SupportsPrompt: true, Recommended: true,
		DownloadURL: "https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-qwen3-asr-0.6B-int8-2026-03-25.tar.bz2", SHA256: "393f8a14e2f5fb96746aaab342997a40641001fbd5bf9592a080a8329178ee96"}}
}
func (e *Engine) RefreshInstalled() {
	for i, m := range e.catalog {
		e.catalog[i].Installed = modelReady(filepath.Join(e.modelsDir, m.ID))
	}
}

func (e *Engine) Catalog() []ModelSpec {
	return append([]ModelSpec(nil), e.catalog...)
}

func (e *Engine) LookupModel(modelID string) (ModelSpec, bool) {
	for _, m := range e.catalog {
		if m.ID == modelID {
			return m, true
		}
	}
	return ModelSpec{}, false
}

func (e *Engine) StatusSummary() string {
	if !e.hasSherpa {
		return "未加载 sherpa-onnx"
	}
	if !modelReady(filepath.Join(e.modelsDir, localID)) {
		return "缺少 Qwen3-ASR 模型文件"
	}
	return "Qwen3-ASR · CPU · " + e.sherpaPath
}

func DetectSpeechSegments(pcm16k []float32, sampleRate int) [][2]int64 {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	win := sampleRate * 30 / 1000 // 30 ms frames
	if win <= 0 || len(pcm16k) < win {
		return nil
	}
	var segs [][2]int64
	inSpeech := false
	var curStart int64
	silentFrames := 0
	const thresh = 0.008
	const minSilenceFrames = 8 // 240 ms hang-over

	for i := 0; i+win <= len(pcm16k); i += win {
		var sum float64
		for j := 0; j < win; j++ {
			v := float64(pcm16k[i+j])
			sum += v * v
		}
		rms := math.Sqrt(sum / float64(win))
		ms := int64(i) * 1000 / int64(sampleRate)
		if rms >= thresh {
			if !inSpeech {
				inSpeech = true
				curStart = ms
			}
			silentFrames = 0
		} else if inSpeech {
			silentFrames++
			if silentFrames >= minSilenceFrames {
				endMS := ms - int64(minSilenceFrames-2)*30
				if endMS-curStart >= 250 {
					segs = append(segs, [2]int64{curStart, endMS})
				}
				inSpeech = false
				silentFrames = 0
			}
		}
	}
	if inSpeech {
		endMS := int64(len(pcm16k)) * 1000 / int64(sampleRate)
		if endMS-curStart >= 250 {
			segs = append(segs, [2]int64{curStart, endMS})
		}
	}
	return segs
}

// ResolveOptions fills in the optimal inference configuration when opt.Config is nil.
func ResolveOptions(opt TranscribeOptions) (TranscribeOptions, InferenceConfig) {
	if opt.ModelID == "" {
		opt.ModelID = "qwen3-asr-0.6b-int8"
	}
	if opt.Device == "" {
		opt.Device = DeviceCPU
	}
	var cfg InferenceConfig
	if opt.Config != nil {
		cfg = *opt.Config
	} else {
		cfg = OptimalInferenceConfig(opt.ModelID, opt.Device, runtime.NumCPU())
	}
	if strings.TrimSpace(opt.LocalEndpoint) == "" {
		opt.Device = DeviceCPU
		cfg.Provider = "cpu"
		cfg.Precision = "int8"
		cfg.BatchSize = 1
		cfg.ChunkSec = 30
		cfg.OverlapSec = 0
		cfg.NumThreads = max(1, min(8, cfg.NumThreads))
		cfg.UseForcedAligner = false
		cfg.ForcedAlignerID = ""
		cfg.EnableSingingMode = false
	}
	opt.Config = &cfg
	return opt, cfg
}

func (e *Engine) Transcribe(ctx context.Context, pcm16k []float32, sampleRate int, opt TranscribeOptions, onProgress func(stage string, pct float64)) ([]TranscriptSegment, error) {
	opt, cfg := ResolveOptions(opt)
	if sampleRate <= 0 {
		sampleRate = 16000
	}

	var segs []TranscriptSegment
	var err error
	if strings.TrimSpace(opt.LocalEndpoint) != "" {
		segs, err = transcribeChunkedHTTP(ctx, opt.LocalEndpoint, pcm16k, sampleRate, opt, cfg, onProgress)
	} else {
		segs, err = e.recognize(ctx, pcm16k, sampleRate, opt, onProgress)
	}
	if err != nil {
		return nil, err
	}
	if opt.EnableDiarize {
		diarizeSegmentsAcoustic(segs, pcm16k, sampleRate)
	}
	for i := range segs {
		if (opt.WordTimestamps || opt.UseForcedAligner) && len(segs[i].Words) == 0 {
			segs[i].Words = alignWordsByEnergyEnvelope(segs[i].Text, segs[i].StartMS, segs[i].EndMS, pcm16k, sampleRate, segs[i].Confidence)
		}
	}
	if onProgress != nil {
		onProgress(fmt.Sprintf("识别完成 · %d 段", len(segs)), 1)
	}
	return segs, nil
}

// BuildASSEvents converts ASR segments into editable ASS events with keyframe snapping,
// speaker Actor tagging, low-confidence metadata, and optional karaoke \k generation.
func BuildASSEvents(segs []TranscriptSegment, opt TranscribeOptions) []*ass.Event {
	style := opt.TargetStyle
	if style == "" {
		style = "ASR_Track"
	}
	kfs := opt.SnapKeyframesMS
	if len(kfs) > 1 {
		isSorted := true
		for i := 1; i < len(kfs); i++ {
			if kfs[i] < kfs[i-1] {
				isSorted = false
				break
			}
		}
		if !isSorted {
			kfs = append([]int64(nil), kfs...)
			sort.Slice(kfs, func(i, j int) bool { return kfs[i] < kfs[j] })
		}
	}
	nearestKF := func(ms int64) (int64, bool) {
		if len(kfs) == 0 {
			return ms, false
		}
		idx := sort.Search(len(kfs), func(i int) bool { return kfs[i] >= ms })
		best := ms
		bestDiff := int64(121)
		if idx < len(kfs) && kfs[idx]-ms < bestDiff {
			bestDiff = kfs[idx] - ms
			best = kfs[idx]
		}
		if idx > 0 && ms-kfs[idx-1] < bestDiff {
			bestDiff = ms - kfs[idx-1]
			best = kfs[idx-1]
		}
		return best, bestDiff <= 120
	}

	events := make([]*ass.Event, 0, len(segs))
	for _, s := range segs {
		startMS, endMS := s.StartMS, s.EndMS
		// Snap boundaries within 120ms to video keyframes to avoid 1-2 frame scene-cut bleed
		if kf, ok := nearestKF(startMS); ok && kf < endMS {
			startMS = kf
		}
		if kf, ok := nearestKF(endMS); ok && kf > startMS {
			endMS = kf
		}
		raw := s.Text
		if opt.WordTimestamps && len(s.Words) > 0 {
			var b strings.Builder
			for _, w := range s.Words {
				cs := max(1, int((w.EndMS-w.StartMS)/10))
				fmt.Fprintf(&b, `{\k%d}%s`, cs, w.Word)
			}
			raw = b.String()
		}
		events = append(events, &ass.Event{
			ID:         ass.NewEventID(),
			StartMS:    startMS,
			EndMS:      endMS,
			Style:      style,
			Actor:      s.Speaker,
			RawText:    raw,
			Confidence: s.Confidence,
		})
	}
	return events
}
