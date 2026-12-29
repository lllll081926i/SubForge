// SPDX-License-Identifier: GPL-3.0-or-later
package asr

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// AudioChunk represents one VAD-aligned slice of a long audio track for concurrent ASR inference.
type AudioChunk struct {
	Index   int
	StartMS int64
	EndMS   int64
	Samples []float32
}

// SplitAudioIntoChunks partitions long audio (> cfg.ChunkSec) into VAD-aligned slices
// capped at cfg.ChunkSec so 1-2 hour movies transcribe concurrently without OOM or HTTP timeouts.
func SplitAudioIntoChunks(pcm []float32, sampleRate int, cfg InferenceConfig) []AudioChunk {
	return splitAudio(pcm, sampleRate, cfg, true)
}
func splitAudio(pcm []float32, sampleRate int, cfg InferenceConfig, vadEnabled bool) []AudioChunk {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	maxChunkMS := int64(cfg.ChunkSec) * 1000
	if maxChunkMS <= 0 {
		maxChunkMS = 45000
	}
	totalMS := int64(len(pcm)) * 1000 / int64(sampleRate)
	if totalMS <= maxChunkMS {
		// 短音频保留原始时间原点，让服务端标注直接对应视频时间。
		if vadEnabled && len(DetectSpeechSegments(pcm, sampleRate)) == 0 {
			return nil
		}
		return []AudioChunk{{Index: 0, StartMS: 0, EndMS: totalMS, Samples: pcm}}
	}

	overlapMS := int64(cfg.OverlapSec * 1000)
	if overlapMS < 500 || overlapMS >= maxChunkMS/2 {
		overlapMS = min(1500, maxChunkMS/4)
	}
	var chunks []AudioChunk
	appendBounded := func(startMS, endMS int64) {
		if endMS-startMS <= maxChunkMS {
			chunks = appendChunk(chunks, pcm, sampleRate, startMS, endMS)
			return
		}
		stepMS := maxChunkMS - overlapMS
		for pos := startMS; pos < endMS; pos += stepMS {
			e := min(endMS, pos+maxChunkMS)
			chunks = appendChunk(chunks, pcm, sampleRate, pos, e)
			if e >= endMS {
				break
			}
		}
	}

	var vad [][2]int64
	if vadEnabled {
		vad = DetectSpeechSegments(pcm, sampleRate)
	}
	if len(vad) > 0 {
		curStart := max(int64(0), vad[0][0]-200)
		curEnd := vad[0][1]
		for _, rg := range vad[1:] {
			if rg[1]-curStart > maxChunkMS {
				appendBounded(curStart, min(totalMS, curEnd+200))
				curStart = max(int64(0), rg[0]-200)
				curEnd = rg[1]
			} else {
				curEnd = rg[1]
			}
		}
		appendBounded(curStart, min(totalMS, curEnd+200))
	}

	if !vadEnabled {
		appendBounded(0, totalMS)
	}
	return chunks
}

func appendChunk(chunks []AudioChunk, pcm []float32, sr int, startMS, endMS int64) []AudioChunk {
	s0 := max(0, int(startMS*int64(sr)/1000))
	s1 := min(len(pcm), int(endMS*int64(sr)/1000))
	if s1 <= s0 {
		return chunks
	}
	return append(chunks, AudioChunk{
		Index:   len(chunks),
		StartMS: startMS,
		EndMS:   endMS,
		Samples: pcm[s0:s1],
	})
}

// transcribeChunkedHTTP runs VAD-chunked concurrent inference against a local Qwen3-ASR / vLLM
// OpenAI-compatible HTTP endpoint and stitches all global timestamps cleanly.
func transcribeChunkedHTTP(ctx context.Context, endpoint string, pcm []float32, sampleRate int, opt TranscribeOptions, cfg InferenceConfig, onProgress func(stage string, pct float64)) ([]TranscriptSegment, error) {
	chunks := splitAudio(pcm, sampleRate, cfg, opt.EnableVAD)
	if len(chunks) == 0 {
		return nil, ctx.Err()
	}
	if len(chunks) == 1 && chunks[0].StartMS == 0 && len(chunks[0].Samples) == len(pcm) {
		return transcribeViaLocalHTTP(ctx, endpoint, pcm, sampleRate, opt, cfg)
	}

	workers := cfg.BatchSize
	if workers <= 0 {
		workers = 2
	}
	if workers > 4 {
		workers = 4
	}
	if workers > len(chunks) {
		workers = len(chunks)
	}

	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()

	type chunkResult struct {
		idx  int
		segs []TranscriptSegment
		err  error
	}
	jobs := make(chan AudioChunk, len(chunks))
	results := make(chan chunkResult, len(chunks))
	var completed int32

	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ch := range jobs {
				if runCtx.Err() != nil {
					return
				}
				segs, err := transcribeViaLocalHTTP(runCtx, endpoint, ch.Samples, sampleRate, opt, cfg)
				if err != nil {
					cancel()
					results <- chunkResult{idx: ch.Index, err: err}
					return
				}
				for i := range segs {
					segs[i].StartMS += ch.StartMS
					segs[i].EndMS += ch.StartMS
					for j := range segs[i].Words {
						segs[i].Words[j].StartMS += ch.StartMS
						segs[i].Words[j].EndMS += ch.StartMS
					}
				}
				done := atomic.AddInt32(&completed, 1)
				if onProgress != nil {
					pct := 0.25 + 0.65*float64(done)/float64(len(chunks))
					onProgress(fmt.Sprintf("2/4 并发分块推理 (%d/%d 块 · %s)...", done, len(chunks), opt.ModelID), pct)
				}
				results <- chunkResult{idx: ch.Index, segs: segs}
			}
		}()
	}

	for _, ch := range chunks {
		jobs <- ch
	}
	close(jobs)
	wg.Wait()
	close(results)

	var all []TranscriptSegment
	for res := range results {
		if res.err != nil {
			return nil, fmt.Errorf("chunk %d failed: %w", res.idx, res.err)
		}
		all = append(all, res.segs...)
	}

	if err := ctx.Err(); err != nil {
		return nil, err
	}
	// Sort by global StartMS and deduplicate tiny overlap duplicates
	sort.Slice(all, func(i, j int) bool {
		if all[i].StartMS == all[j].StartMS {
			return all[i].EndMS < all[j].EndMS
		}
		return all[i].StartMS < all[j].StartMS
	})
	var stitched []TranscriptSegment
	for _, seg := range all {
		if len(stitched) > 0 {
			prev := &stitched[len(stitched)-1]
			if seg.Text == prev.Text && seg.StartMS <= prev.EndMS {
				continue
			}
			if seg.StartMS < prev.EndMS {
				seg.StartMS = prev.EndMS
			}
		}
		if seg.EndMS > seg.StartMS {
			stitched = append(stitched, seg)
		}
	}
	return stitched, nil
}

// MirrorURLForModel rewrites download URLs to fast regional mirrors (ModelScope CN / HF-Mirror).
func MirrorURLForModel(spec ModelSpec, mirror string) string {
	url := spec.DownloadURL
	switch strings.ToLower(strings.TrimSpace(mirror)) {
	case "modelscope", "cn":
		if strings.HasPrefix(spec.ID, "qwen3-asr-1.7b") {
			return "https://www.modelscope.cn/models/Qwen/Qwen3-ASR-1.7B"
		}
		if strings.HasPrefix(spec.ID, "qwen3-forced-aligner") {
			return "https://www.modelscope.cn/models/Qwen/Qwen3-ForcedAligner-0.6B"
		}
		if strings.HasPrefix(spec.ID, "qwen3-asr-0.6b") {
			return "https://www.modelscope.cn/models/Qwen/Qwen3-ASR-0.6B"
		}
		return strings.ReplaceAll(url, "https://huggingface.co/", "https://hf-mirror.com/")
	case "hf-mirror":
		return strings.ReplaceAll(url, "https://huggingface.co/", "https://hf-mirror.com/")
	default:
		return url
	}
}
