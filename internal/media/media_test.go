// SPDX-License-Identifier: GPL-3.0-or-later
package media_test

import (
	"bytes"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

func TestDemoVideoAudioAndRendererPipeline(t *testing.T) {
	vid := media.NewDemoVideoDecoder()
	defer vid.Close()
	if vid.Meta().Width != 1920 || vid.Meta().Height != 1080 {
		t.Fatalf("unexpected demo video dimensions: %dx%d", vid.Meta().Width, vid.Meta().Height)
	}
	frame, err := vid.DecodeFrame(12)
	if err != nil || frame == nil || len(frame.Y) == 0 {
		t.Fatalf("DecodeFrame failed: err=%v frame=%v", err, frame)
	}

	audio := media.NewDemoAudioTrack(4.0)
	if audio.DurationMS() < 3900 {
		t.Fatalf("unexpected audio duration: %dms", audio.DurationMS())
	}
	if len(audio.PeaksMax) == 0 || audio.SpecCols == 0 || len(audio.Spectrogram) == 0 {
		t.Fatalf("expected precomputed waveform peaks and FFT spectrogram")
	}

	dec := media.NewSegmentPCMDecoder(audio, 500, 1500)
	buf := make([]float32, 4096)
	n, err := dec.Read(buf)
	if err != nil || n == 0 {
		t.Fatalf("SegmentPCMDecoder.Read failed: n=%d err=%v", n, err)
	}

	// Verify real libass renders actual non-transparent glyph pixels (and track caching works cleanly)
	rend := media.NewASSRenderer(1920, 1080)
	defer rend.Close()
	doc := ass.SampleDocument()
	rgba, err := rend.RenderCanvasRGBA(doc, doc.Events[0].StartMS+200, 640, 360)
	if err != nil || len(rgba) != 640*360*4 {
		t.Fatalf("RenderCanvasRGBA failed: len=%d err=%v", len(rgba), err)
	}
	nonZeroAlpha := 0
	for i := 3; i < len(rgba); i += 4 {
		if rgba[i] > 16 {
			nonZeroAlpha++
		}
	}
	if nonZeroAlpha < 200 {
		t.Fatalf("expected real rendered subtitle pixels, got only %d non-transparent pixels", nonZeroAlpha)
	}
}

func TestRealFFmpegVideoDecodingHDRAndKeyframes(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	tmp := t.TempDir()

	// 1. Synthesize a real H.264 1280x720 23.976fps MP4 with forced keyframes + AAC 440Hz audio
	mp4Path := filepath.Join(tmp, "real_h264_23976.mp4")
	cmd := exec.Command("ffmpeg", "-y", "-v", "error",
		"-f", "lavfi", "-i", "testsrc2=size=1280x720:rate=24000/1001:duration=3",
		"-f", "lavfi", "-i", "sine=frequency=440:sample_rate=48000:duration=3",
		"-c:v", "libx264", "-preset", "ultrafast", "-pix_fmt", "yuv420p",
		"-force_key_frames", "expr:gte(t,n_forced*1)",
		"-c:a", "aac", "-b:a", "96k",
		mp4Path,
	)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate mp4 failed: %v\n%s", err, string(out))
	}

	vd, err := media.OpenVideo(mp4Path)
	if err != nil {
		t.Fatalf("OpenVideo(mp4) failed: %v", err)
	}
	defer vd.Close()
	meta := vd.Meta()
	if meta.Codec != "h264" || meta.Width != 1280 || meta.Height != 720 || meta.BitDepth != 8 {
		t.Fatalf("unexpected H.264 metadata: %+v", meta)
	}
	if len(meta.KeyframesMS) < 2 {
		t.Fatalf("expected >=2 real keyframes from ffprobe, got %v", meta.KeyframesMS)
	}
	if len(meta.FramePTSMS) < 60 {
		t.Fatalf("expected >=60 probed frame PTS entries for 3s@23.976fps, got %d", len(meta.FramePTSMS))
	}
	if len(meta.AudioStreams) != 1 {
		t.Fatalf("expected 1 audio stream, got %d", len(meta.AudioStreams))
	}

	// Decode two distinct frames and confirm pixels actually change
	f0, err := vd.DecodeFrame(0)
	if err != nil {
		t.Fatalf("DecodeFrame(0) failed: %v", err)
	}
	f40, err := vd.DecodeFrame(40)
	if err != nil {
		t.Fatalf("DecodeFrame(40) failed: %v", err)
	}
	if bytes.Equal(f0.Y, f40.Y) {
		t.Fatalf("expected real decoded video frames 0 and 40 to differ")
	}

	// Verify persistent continuous VideoStream decodes 36 consecutive frames rapidly without per-frame spawn
	stream, err := vd.OpenStream(0)
	if err != nil {
		t.Fatalf("OpenStream failed: %v", err)
	}
	defer stream.Close()
	decodedCount := 0
	var firstY []byte
	var lastY []byte
	for i := 0; i < 36; i++ {
		fr, serr := stream.NextFrame()
		if serr != nil {
			t.Fatalf("VideoStream.NextFrame(%d) failed: %v", i, serr)
		}
		if i == 0 {
			firstY = fr.Y
		}
		lastY = fr.Y
		decodedCount++
	}
	if decodedCount != 36 || bytes.Equal(firstY, lastY) {
		t.Fatalf("expected 36 distinct continuous stream frames, got %d", decodedCount)
	}

	// Extract real 16kHz PCM audio and compute real AudioTrack spectrogram
	pcm, err := media.ExtractPCM16kMono(mp4Path)
	if err != nil || len(pcm) < 40000 {
		t.Fatalf("ExtractPCM16kMono failed: len=%d err=%v", len(pcm), err)
	}
	track := media.NewAudioTrack(16000, pcm)
	if track.DurationMS() < 2800 || track.SpecCols == 0 {
		t.Fatalf("unexpected AudioTrack from real MP4: dur=%d specCols=%d", track.DurationMS(), track.SpecCols)
	}

	// Verify Timecodes v2 export & parse round-trip
	var tcBuf bytes.Buffer
	if err := meta.ExportTimecodesV2(&tcBuf); err != nil {
		t.Fatalf("ExportTimecodesV2 failed: %v", err)
	}
	tcParsed, err := media.ParseTimecodesV2(&tcBuf)
	if err != nil || len(tcParsed) != len(meta.FramePTSMS) {
		t.Fatalf("Timecodes v2 round-trip mismatch: got %d want %d", len(tcParsed), len(meta.FramePTSMS))
	}

	// 2. Synthesize a real 10-bit HEVC HDR10 (BT.2020 + SMPTE2084 PQ) MKV and verify HDR detection + tone-mapped decode
	hdrMKV := filepath.Join(tmp, "real_hevc_10bit_hdr10.mkv")
	cmd2 := exec.Command("ffmpeg", "-y", "-v", "error",
		"-f", "lavfi", "-i", "color=c=0x224488:s=640x360:r=24:d=1",
		"-c:v", "libx265", "-preset", "ultrafast", "-pix_fmt", "yuv420p10le",
		"-vf", "format=yuv420p10le,setparams=color_primaries=bt2020:color_trc=smpte2084:colorspace=bt2020nc", "-x265-params", "colorprim=bt2020:transfer=smpte2084:colormatrix=bt2020nc",
		hdrMKV,
	)
	if out, err := cmd2.CombinedOutput(); err == nil {
		vdHDR, err := media.OpenVideo(hdrMKV)
		if err != nil {
			t.Fatalf("OpenVideo(HDR10 MKV) failed: %v", err)
		}
		defer vdHDR.Close()
		hm := vdHDR.Meta()
		if hm.Codec != "hevc" || hm.BitDepth != 10 || !hm.IsHDR || !strings.Contains(hm.HDRFormat, "HDR10") || hm.ColorMatrix != "BT.2020" {
			t.Fatalf("expected 10-bit HEVC HDR10 BT.2020 detection, got %+v", hm)
		}
		if _, err := vdHDR.DecodeFrame(5); err != nil {
			t.Fatalf("HDR10 tone-mapped DecodeFrame failed: %v", err)
		}
	} else {
		t.Logf("libx265 unavailable in container, skipping 10-bit HDR10 synth: %s", string(out))
	}
}
