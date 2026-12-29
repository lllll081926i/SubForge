// SPDX-License-Identifier: GPL-3.0-or-later
package media

import (
	"io"
	"math"
	"runtime"
	"sync"
)

const stftFFTSize = 256

var (
	hannWin256  [stftFFTSize]float32
	bitRev256   [stftFFTSize]uint8
	twiddleRe   [8][stftFFTSize / 2]float32
	twiddleIm   [8][stftFFTSize / 2]float32
	stftLUTOnce sync.Once
)

func initSTFTLUTs() {
	stftLUTOnce.Do(func() {
		for i := 0; i < stftFFTSize; i++ {
			hannWin256[i] = float32(0.5 * (1.0 - math.Cos(2.0*math.Pi*float64(i)/float64(stftFFTSize-1))))
			// 8-bit bit reversal for N=256
			r := uint8(0)
			x := uint8(i)
			for b := 0; b < 8; b++ {
				r = (r << 1) | (x & 1)
				x >>= 1
			}
			bitRev256[i] = r
		}
		for stage := 0; stage < 8; stage++ {
			size := 1 << (stage + 1)
			half := size >> 1
			angStep := -2.0 * math.Pi / float64(size)
			for j := 0; j < half; j++ {
				ang := angStep * float64(j)
				twiddleRe[stage][j] = float32(math.Cos(ang))
				twiddleIm[stage][j] = float32(math.Sin(ang))
			}
		}
	})
}

// AudioTrack stores decoded mono float32 PCM along with precomputed multi-resolution
// waveform peaks and STFT spectrogram columns for 120fps GPU rendering.
type AudioTrack struct {
	SampleRate  int
	Samples     []float32
	PeakStep    int       // samples per peak bucket (e.g. 256)
	PeaksMin    []float32 // min amplitude per bucket
	PeaksMax    []float32 // max amplitude per bucket
	SpecHop     int       // samples per STFT frame (e.g. 512)
	SpecBins    int       // frequency bins per column (e.g. 64)
	Spectrogram []float32 // flattened [col * SpecBins + bin] in 0..1 dB scale
	SpecCols    int
}

// NewAudioTrack builds waveform peaks and Hann-windowed Radix-2 FFT spectrogram from PCM samples.
func NewAudioTrack(sampleRate int, samples []float32) *AudioTrack {
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	t := &AudioTrack{
		SampleRate: sampleRate,
		Samples:    samples,
		PeakStep:   256,
		SpecHop:    512,
		SpecBins:   64,
	}
	t.computePeaks()
	t.computeSpectrogram()
	return t
}

var (
	demoSinLUT  [1024]float32
	demoSinOnce sync.Once
)

func initDemoSinLUT() {
	demoSinOnce.Do(func() {
		for i := range demoSinLUT {
			demoSinLUT[i] = float32(math.Sin(2.0 * math.Pi * float64(i) / 1024.0))
		}
	})
}

// NewDemoAudioTrack synthesizes a realistic speech-cadence audio track aligned to SampleDocument()
// so the user can test waveform/spectrogram timing immediately on launch.
func NewDemoAudioTrack(durationSec float64) *AudioTrack {
	initDemoSinLUT()
	const sr = 16000
	n := int(durationSec * float64(sr))
	samples := make([]float32, n)
	bursts := [][2]int{
		{int(1.2 * sr), int(4.1 * sr)},
		{int(4.3 * sr), int(7.2 * sr)},
		{int(7.9 * sr), int(10.6 * sr)},
		{int(11.2 * sr), int(15.8 * sr)},
		{int(16.2 * sr), int(18.9 * sr)},
	}
	// Fixed-point 10.22 phase accumulators for 1024-entry sine LUT (0 math.Sin calls!)
	scale := float64(uint64(1)<<32) / float64(sr)
	step1 := uint32(210.0 * scale)
	step2 := uint32(540.0 * scale)
	step3 := uint32(1280.0 * scale)
	stepEnv := uint32((9.5 / (2.0 * math.Pi)) * scale)
	var p1, p2, p3, pEnv uint32
	bIdx := 0
	for i := 0; i < n; i++ {
		for bIdx < len(bursts) && i > bursts[bIdx][1] {
			bIdx++
		}
		amp := float32(0.03)
		if bIdx < len(bursts) && i >= bursts[bIdx][0] {
			ev := demoSinLUT[pEnv>>22]
			if ev < 0 {
				ev = -ev
			}
			amp = 0.35 + 0.45*ev
		}
		v := amp * (0.55*demoSinLUT[p1>>22] + 0.30*demoSinLUT[p2>>22] + 0.15*demoSinLUT[p3>>22])
		samples[i] = v
		p1 += step1
		p2 += step2
		p3 += step3
		pEnv += stepEnv
	}
	return NewAudioTrack(sr, samples)
}

func (t *AudioTrack) DurationMS() int64 {
	if t.SampleRate == 0 {
		return 0
	}
	return int64(len(t.Samples)) * 1000 / int64(t.SampleRate)
}

func (t *AudioTrack) computePeaks() {
	if len(t.Samples) == 0 || t.PeakStep <= 0 {
		return
	}
	buckets := (len(t.Samples) + t.PeakStep - 1) / t.PeakStep
	t.PeaksMin = make([]float32, buckets)
	t.PeaksMax = make([]float32, buckets)
	for b := 0; b < buckets; b++ {
		start := b * t.PeakStep
		end := min(len(t.Samples), start+t.PeakStep)
		mn := t.Samples[start]
		mx := mn
		for i := start + 1; i < end; i++ {
			v := t.Samples[i]
			if v < mn {
				mn = v
			}
			if v > mx {
				mx = v
			}
		}
		t.PeaksMin[b] = mn
		t.PeaksMax[b] = mx
	}
}

func (t *AudioTrack) computeSpectrogram() {
	if len(t.Samples) < stftFFTSize || t.SpecHop <= 0 {
		return
	}
	t.SpecCols = (len(t.Samples) - stftFFTSize) / t.SpecHop
	if t.SpecCols <= 0 {
		return
	}
	initSTFTLUTs()
	t.Spectrogram = make([]float32, t.SpecCols*t.SpecBins)

	runRange := func(cStart, cEnd int) {
		var re [stftFFTSize]float32
		var im [stftFFTSize]float32
		const invN = float32(1.0 / float64(stftFFTSize))
		const logScale = float32(20.0 / 60.0 / math.Ln10)
		for c := cStart; c < cEnd; c++ {
			off := c * t.SpecHop
			src := t.Samples[off : off+stftFFTSize]
			// Load directly into bit-reversed order + Hann window in one pass!
			for i := 0; i < stftFFTSize; i++ {
				re[bitRev256[i]] = src[i] * hannWin256[i]
				im[i] = 0
			}
			// 8-stage Radix-2 FFT using precomputed twiddle LUTs (0 trig calls!)
			for stage := 0; stage < 8; stage++ {
				size := 1 << (stage + 1)
				half := size >> 1
				twRe := &twiddleRe[stage]
				twIm := &twiddleIm[stage]
				for i := 0; i < stftFFTSize; i += size {
					for j := 0; j < half; j++ {
						k1 := i + j
						k2 := k1 + half
						wr := twRe[j]
						wi := twIm[j]
						tr := re[k2]*wr - im[k2]*wi
						ti := re[k2]*wi + im[k2]*wr
						ur := re[k1]
						ui := im[k1]
						re[k1] = ur + tr
						im[k1] = ui + ti
						re[k2] = ur - tr
						im[k2] = ui - ti
					}
				}
			}
			dst := t.Spectrogram[c*t.SpecBins : (c+1)*t.SpecBins]
			for b := 0; b < t.SpecBins; b++ {
				i0 := b * 2
				i1 := i0 + 1
				m0 := float32(math.Sqrt(float64(re[i0]*re[i0] + im[i0]*im[i0])))
				m1 := float32(math.Sqrt(float64(re[i1]*re[i1] + im[i1]*im[i1])))
				mag := (m0+m1)*invN + 1e-6
				norm := 1.0 + float32(math.Log(float64(mag)))*logScale
				if norm < 0 {
					norm = 0
				} else if norm > 1 {
					norm = 1
				}
				dst[b] = norm
			}
		}
	}

	workers := runtime.GOMAXPROCS(0)
	if workers <= 1 || t.SpecCols < 64 {
		runRange(0, t.SpecCols)
		return
	}
	if workers > t.SpecCols/32 {
		workers = max(1, t.SpecCols/32)
	}
	var wg sync.WaitGroup
	chunk := (t.SpecCols + workers - 1) / workers
	for w := 0; w < workers; w++ {
		c0 := w * chunk
		c1 := min(t.SpecCols, c0+chunk)
		if c0 >= c1 {
			break
		}
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			runRange(a, b)
		}(c0, c1)
	}
	wg.Wait()
}

// SegmentPCMDecoder implements mygo/audio.Decoder for ultra-low-latency Aegisub Q/W/E/R auditioning.
type SegmentPCMDecoder struct {
	mu         sync.Mutex
	samples    []float32
	sampleRate int
	pos        int64
}

func NewSegmentPCMDecoder(track *AudioTrack, startMS, endMS int64) *SegmentPCMDecoder {
	if track == nil || track.SampleRate <= 0 {
		return &SegmentPCMDecoder{sampleRate: 16000}
	}
	sr := track.SampleRate
	n := len(track.Samples)
	s0 := int(startMS * int64(sr) / 1000)
	if s0 < 0 {
		s0 = 0
	}
	if s0 > n {
		s0 = n
	}
	s1 := int(endMS * int64(sr) / 1000)
	if s1 < s0 {
		s1 = s0
	}
	if s1 > n {
		s1 = n
	}
	return &SegmentPCMDecoder{
		samples:    track.Samples[s0:s1],
		sampleRate: sr,
	}
}

func (d *SegmentPCMDecoder) SampleRate() int { return d.sampleRate }
func (d *SegmentPCMDecoder) Channels() int   { return 1 }
func (d *SegmentPCMDecoder) Len() int64      { return int64(len(d.samples)) }

func (d *SegmentPCMDecoder) SetPosition(frame int64) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if frame < 0 {
		frame = 0
	}
	if frame > int64(len(d.samples)) {
		frame = int64(len(d.samples))
	}
	d.pos = frame
	return nil
}

func (d *SegmentPCMDecoder) Read(buf []float32) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.pos >= int64(len(d.samples)) {
		return 0, io.EOF
	}
	n := copy(buf, d.samples[d.pos:])
	d.pos += int64(n)
	if n == 0 {
		return 0, io.EOF
	}
	return n, nil
}
