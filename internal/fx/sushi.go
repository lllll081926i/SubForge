// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"math"

	"github.com/subforge/subforge/internal/ass"
)

// ComputeAudioShiftMS estimates the exact global time offset (in ms) between a source audio
// track (e.g. TV release) and a destination audio track (e.g. Blu-ray Remux) using normalized
// RMS energy-envelope cross-correlation (inspired by tp7/Sushi).
// Positive shiftMS means dst occurs LATER than src (add shiftMS to subtitle timestamps).
func ComputeAudioShiftMS(srcPCM, dstPCM []float32, sampleRate int, maxShiftSec float64) (shiftMS int64, confidence float64) {
	if sampleRate <= 0 || len(srcPCM) == 0 || len(dstPCM) == 0 {
		return 0, 0
	}
	const hopMS = 10 // 10 ms resolution
	hop := sampleRate * hopMS / 1000
	if hop <= 0 {
		hop = 160
	}
	srcEnv := rmsEnvelope(srcPCM, hop)
	dstEnv := rmsEnvelope(dstPCM, hop)
	if len(srcEnv) < 10 || len(dstEnv) < 10 {
		return 0, 0
	}
	normalizeZeroMean(srcEnv)
	normalizeZeroMean(dstEnv)

	maxLag := int(maxShiftSec * 1000.0 / float64(hopMS))
	if maxLag <= 0 {
		maxLag = 500 // default ±5 seconds
	}
	if maxLag >= len(srcEnv)-1 {
		maxLag = len(srcEnv) - 2
	}

	bestLag := 0
	bestCorr := -1.0
	for lag := -maxLag; lag <= maxLag; lag++ {
		var sum, normA, normB float64
		for i := 0; i < len(srcEnv); i++ {
			j := i + lag
			if j < 0 || j >= len(dstEnv) {
				continue
			}
			a, b := srcEnv[i], dstEnv[j]
			sum += a * b
			normA += a * a
			normB += b * b
		}
		if normA > 0 && normB > 0 {
			c := sum / math.Sqrt(normA*normB)
			if c > bestCorr {
				bestCorr = c
				bestLag = lag
			}
		}
	}
	if bestCorr < 0 {
		bestCorr = 0
	}
	return int64(bestLag * hopMS), bestCorr
}

func rmsEnvelope(pcm []float32, hop int) []float64 {
	n := len(pcm) / hop
	env := make([]float64, n)
	for i := 0; i < n; i++ {
		off := i * hop
		var s float64
		for j := 0; j < hop; j++ {
			v := float64(pcm[off+j])
			s += v * v
		}
		env[i] = math.Sqrt(s / float64(hop))
	}
	return env
}

func normalizeZeroMean(x []float64) {
	var mean float64
	for _, v := range x {
		mean += v
	}
	mean /= float64(len(x))
	for i := range x {
		x[i] -= mean
	}
}

// ShiftDocument shifts all events by deltaMS (clamped >= 0).
func ShiftDocument(doc *ass.Document, deltaMS int64) int {
	n := 0
	for _, ev := range doc.Events {
		ev.StartMS += deltaMS
		ev.EndMS += deltaMS
		if ev.StartMS < 0 {
			ev.StartMS = 0
		}
		if ev.EndMS < 0 {
			ev.EndMS = 0
		}
		n++
	}
	return n
}
