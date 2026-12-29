// SPDX-License-Identifier: GPL-3.0-or-later
package ass_test

import (
	"fmt"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/fx"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

func buildLargeBenchDoc(n int) *ass.Document {
	doc := ass.SampleDocument()
	base := len(doc.Events)
	for i := base; i < n; i++ {
		ev := doc.Events[i%base].Clone()
		ev.ID = ass.NewEventID()
		ev.StartMS = int64(i * 1200)
		ev.EndMS = int64(i*1200 + 1000)
		if i%3 == 0 {
			ev.RawText = fmt.Sprintf(`{\an8\pos(960,120)\blur2.5\fad(150,150)}第 %d 句字幕\N第二行测试`, i)
		}
		doc.Events = append(doc.Events, ev)
	}
	return doc
}

func BenchmarkStripTags5k(b *testing.B) {
	doc := buildLargeBenchDoc(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for _, ev := range doc.Events {
			_ = ass.StripTags(ev.RawText)
		}
	}
}

func BenchmarkTimingPostProcess5k(b *testing.B) {
	base := buildLargeBenchDoc(5000)
	kfs := make([]int64, 2000)
	for i := range kfs {
		kfs[i] = int64(i * 3000)
	}
	opt := ass.DefaultTPPOptions(kfs, 6_000_000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		doc := base.Clone()
		_ = ass.TimingPostProcess(doc, opt)
	}
}

func BenchmarkRunQC5k(b *testing.B) {
	doc := buildLargeBenchDoc(5000)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = fx.RunQC(doc, 23.976)
	}
}

func BenchmarkSynthYUVFrame640x360(b *testing.B) {
	vd := media.NewDemoVideoDecoder()
	defer vd.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = vd.DecodeFrame(int64(i % 240))
	}
}

func BenchmarkRenderCanvasRGBA(b *testing.B) {
	doc := buildLargeBenchDoc(200)
	r := media.NewASSRenderer(640, 360)
	defer r.Close()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = r.RenderCanvasRGBA(doc, 4500, 640, 360)
	}
}

func BenchmarkPGSQuantizeAndSplit1080p(b *testing.B) {
	const W, H = 1920, 1080
	rgba := make([]byte, W*H*4)
	for y := 820; y < 980; y++ {
		for x := 320; x < 1600; x++ {
			off := (y*W + x) * 4
			rgba[off] = byte((x * 3) % 256)
			rgba[off+1] = byte((y * 5) % 256)
			rgba[off+2] = byte((x + y) % 256)
			rgba[off+3] = 255
		}
	}
	for y := 80; y < 190; y++ {
		for x := 1050; x < 1720; x++ {
			off := (y*W + x) * 4
			rgba[off] = 240
			rgba[off+1] = 220
			rgba[off+2] = 190
			rgba[off+3] = 255
		}
	}
	opt := pgs.DefaultScenaristDirectOptions()
	q := pgs.FastGoQuantizer{}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		crops := pgs.SplitIntoBDWindows(rgba, W, H)
		if len(crops) > 0 {
			_, _ = q.Quantize(crops[0].RGBA, crops[0].Rect.W, crops[0].Rect.H, opt)
		}
	}
}

func BenchmarkAudioSpectrogram12s(b *testing.B) {
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = media.NewDemoAudioTrack(12.0)
	}
}
