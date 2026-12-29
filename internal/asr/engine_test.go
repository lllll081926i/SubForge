// SPDX-License-Identifier: GPL-3.0-or-later
package asr_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/subforge/subforge/internal/asr"
	"github.com/subforge/subforge/internal/media"
)

func TestQwen3ASROptimalInferenceConfigs(t *testing.T) {
	cudaCfg := asr.OptimalInferenceConfig("qwen3-asr-0.6b-int8", asr.DeviceCUDA, 16)
	if cudaCfg.Provider != "cuda" || cudaCfg.Precision != "bf16" || cudaCfg.BatchSize != 8 {
		t.Fatalf("unexpected CUDA optimal config for Qwen3-ASR-0.6B: %+v", cudaCfg)
	}
	if !cudaCfg.UseForcedAligner || !cudaCfg.EnableSingingMode || cudaCfg.BeamSize != 1 {
		t.Fatalf("expected ForcedAligner + SingingMode + Greedy Beam=1 for Qwen3-ASR-0.6B: %+v", cudaCfg)
	}

	dmlCfg := asr.OptimalInferenceConfig("qwen3-asr-1.7b-int8", asr.DeviceDirectML, 12)
	if dmlCfg.Provider != "dml" || dmlCfg.Precision != "int8" || dmlCfg.BatchSize != 1 || !dmlCfg.UseForcedAligner {
		t.Fatalf("unexpected DirectML optimal config for Qwen3-ASR-1.7B: %+v", dmlCfg)
	}

	whispCfg := asr.OptimalInferenceConfig("whisper-large-v3-turbo-q8", asr.DeviceDirectML, 8)
	if whispCfg.Provider != "vulkan" || whispCfg.BeamSize != 5 || whispCfg.VADThreshold < 0.5 {
		t.Fatalf("unexpected Whisper optimal config: %+v", whispCfg)
	}
}

func TestRealLocalHTTPQwen3ASRWAVMultipartAndAcousticDiarization(t *testing.T) {
	// 1. Synthesize real dual-speaker audio:
	//    [0.5s..1.8s] 135Hz low-pitch voice (Speaker 1)
	//    [2.4s..3.7s] 285Hz high-pitch voice (Speaker 2)
	sr := 16000
	pcm := make([]float32, sr*4)
	for i := sr / 2; i < sr*18/10; i++ {
		pcm[i] = float32(0.65 * math.Sin(2*math.Pi*135.0*float64(i)/float64(sr)))
	}
	for i := sr * 24 / 10; i < sr*37/10; i++ {
		pcm[i] = float32(0.65 * math.Sin(2*math.Pi*285.0*float64(i)/float64(sr)))
	}

	// 2. Start a real OpenAI/vLLM-compatible local Qwen3-ASR HTTP server and verify RIFF WAV + fields
	var gotModel, gotPrompt, gotTemp string
	var gotWAVHeader []byte
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/transcriptions" {
			http.Error(w, "unexpected path "+r.URL.Path, http.StatusNotFound)
			return
		}
		if err := r.ParseMultipartForm(16 << 20); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		gotPrompt = r.FormValue("prompt")
		gotTemp = r.FormValue("temperature")
		f, _, err := r.FormFile("file")
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		defer f.Close()
		raw, _ := io.ReadAll(f)
		if len(raw) >= 12 {
			gotWAVHeader = raw[:12]
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"segments": []map[string]any{
				{
					"start": 0.5, "end": 1.8, "text": "星海就在前方",
					"words": []map[string]any{
						{"word": "星海", "start": 0.5, "end": 0.9, "probability": 0.98},
						{"word": "就在", "start": 0.9, "end": 1.3, "probability": 0.97},
						{"word": "前方", "start": 1.3, "end": 1.8, "probability": 0.99},
					},
				},
				{
					"start": 2.4, "end": 3.7, "text": "快赶去观星台",
				},
			},
		})
	}))
	defer ts.Close()

	eng := asr.NewEngine(t.TempDir())
	opt := asr.TranscribeOptions{
		ModelID:          "qwen3-asr-0.6b-int8",
		Device:           asr.DeviceCUDA,
		EnableVAD:        true,
		EnableDiarize:    true,
		WordTimestamps:   true,
		UseForcedAligner: true,
		Prompt:           "星海, 观星台",
		LocalEndpoint:    ts.URL,
		SnapKeyframesMS:  []int64{480, 2420},
		TargetStyle:      "ASR_Track",
	}
	segs, err := eng.Transcribe(context.Background(), pcm, sr, opt, nil)
	if err != nil {
		t.Fatalf("Transcribe via local HTTP failed: %v", err)
	}
	if !bytes.HasPrefix(gotWAVHeader, []byte("RIFF")) || !bytes.Contains(gotWAVHeader, []byte("WAVE")) {
		t.Fatalf("expected valid RIFF WAVE multipart upload, got %q", string(gotWAVHeader))
	}
	if gotModel != "qwen3-asr-0.6b-int8" || gotPrompt != "星海, 观星台" || gotTemp != "0.00" {
		t.Fatalf("unexpected multipart optimal fields: model=%q prompt=%q temp=%q", gotModel, gotPrompt, gotTemp)
	}
	if len(segs) != 2 {
		t.Fatalf("expected 2 segments, got %d", len(segs))
	}
	// Verify REAL acoustic pitch clustering separated 135Hz vs 285Hz into different speakers!
	if segs[0].Speaker == "" || segs[1].Speaker == "" || segs[0].Speaker == segs[1].Speaker {
		t.Fatalf("expected acoustic F0 diarization to separate 135Hz and 285Hz speakers, got %q vs %q", segs[0].Speaker, segs[1].Speaker)
	}
	// Verify segment 2 (without server words) got real energy-envelope word alignment!
	if len(segs[1].Words) != len([]rune("快赶去观星台")) {
		t.Fatalf("expected energy-envelope forced alignment on seg 1, got %d words", len(segs[1].Words))
	}

	events := asr.BuildASSEvents(segs, opt)
	if events[0].StartMS != 480 || events[1].StartMS != 2420 {
		t.Fatalf("expected keyframe boundary snapping (500->480, 2400->2420), got %d & %d", events[0].StartMS, events[1].StartMS)
	}
	if !strings.Contains(events[0].RawText, `{\k40}星海`) {
		t.Fatalf("expected exact karaoke \\k tags from word timestamps, got %q", events[0].RawText)
	}
}

func TestLocalASRNoModelOrSilence(t *testing.T) {
	eng := asr.NewEngine(t.TempDir())
	track := media.NewDemoAudioTrack(12.0)
	opt := asr.TranscribeOptions{
		ModelID:          "qwen3-asr-0.6b-int8",
		Device:           asr.DeviceDirectML,
		EnableVAD:        true,
		EnableDiarize:    true,
		WordTimestamps:   true,
		UseForcedAligner: true,
		TargetStyle:      "ASR_Track",
	}
	segs, err := eng.Transcribe(context.Background(), track.Samples, track.SampleRate, opt, nil)
	if err == nil || len(segs) != 0 {
		t.Fatal("缺失模型时不能生成文本")
	}
	segs, err = eng.Transcribe(context.Background(), make([]float32, 16000), 16000, opt, nil)
	if err != nil || len(segs) != 0 {
		t.Fatal("静音转写异常", err)
	}
}
func TestNativeQwen(t *testing.T) {
	wav := os.Getenv("SUBFORGE_ES_WAV")
	if wav == "" {
		t.Skip("需提供模型附带的 es1.wav")
	}
	samples, err := media.ExtractPCM16kMono(wav)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := asr.NewEngine("models").Transcribe(context.Background(), samples, 16000, asr.TranscribeOptions{}, nil)
	t.Log(segs)
	if err != nil || len(segs) == 0 || !strings.Contains(strings.ToLower(segs[0].Text), "prenda") {
		t.Fatal("语音识别失败", err)
	}
}

func TestLongAudioChunkedConcurrentASRAndMirrors(t *testing.T) {
	// Synthesize 95 seconds of 16 kHz audio with 3 speech bursts spaced across 3 chunks
	sr := 16000
	pcm := make([]float32, sr*95)
	addBurst := func(sec0, sec1 int, freq float64) {
		for i := sec0 * sr; i < sec1*sr; i++ {
			pcm[i] = float32(0.5 * math.Sin(2*math.Pi*freq*float64(i)/float64(sr)))
		}
	}
	addBurst(5, 8, 160)
	addBurst(52, 55, 240)
	addBurst(88, 91, 180)

	var chunkHits atomic.Int64
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		chunkHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"segments": []map[string]any{
				{"start": 0.2, "end": 2.5, "text": "长视频分块并发转写片段"},
			},
		})
	}))
	defer ts.Close()

	eng := asr.NewEngine(t.TempDir())
	opt := asr.TranscribeOptions{
		ModelID:       "qwen3-asr-0.6b-int8",
		Device:        asr.DeviceCUDA,
		LocalEndpoint: ts.URL,
		EnableVAD:     true,
		EnableDiarize: true,
	}
	segs, err := eng.Transcribe(context.Background(), pcm, sr, opt, nil)
	if err != nil {
		t.Fatalf("chunked concurrent Transcribe failed: %v", err)
	}
	if chunkHits.Load() < 2 || len(segs) < 2 {
		t.Fatalf("expected >=2 concurrent chunk requests for 95s audio, got hits=%d segs=%d", chunkHits.Load(), len(segs))
	}
	// Verify global timestamps were offset accurately (> 45,000ms for later chunks)
	if segs[len(segs)-1].StartMS < 45000 {
		t.Fatalf("expected stitched global timestamp > 45000ms, got %dms", segs[len(segs)-1].StartMS)
	}

	// Verify CN ModelScope mirror resolution for Qwen3-ASR
	spec, _ := eng.LookupModel("qwen3-asr-0.6b-int8")
	cnURL := asr.MirrorURLForModel(spec, "modelscope")
	if !strings.Contains(cnURL, "modelscope.cn/models/Qwen/Qwen3-ASR-0.6B") {
		t.Fatalf("unexpected ModelScope CN mirror URL: %s", cnURL)
	}
}

func TestIncompleteModelAndShortChunks(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(dir+"/qwen3-asr-0.6b-int8", 0755); err != nil {
		t.Fatal(err)
	}
	if asr.NewEngine(dir).Catalog()[0].Installed {
		t.Fatal("空模型目录标记为已安装")
	}
	pcm := make([]float32, 16000*3)
	for i := range pcm {
		pcm[i] = 0.5
	}
	chunks := asr.SplitAudioIntoChunks(pcm, 16000, asr.InferenceConfig{ChunkSec: 1})
	if len(chunks) < 3 || len(chunks) > 6 {
		t.Fatalf("切片步长无效 %d", len(chunks))
	}
}
