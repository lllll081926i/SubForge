package app

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
	"github.com/subforge/subforge/internal/pgs"
)

// 使用相同的真实片源复测。短片至少 100 帧，长片带音轨。
func BenchmarkMediaPath(b *testing.B) {
	path, long := os.Getenv("SUBFORGE_BENCH_VIDEO"), os.Getenv("SUBFORGE_BENCH_LONG")
	if path == "" || long == "" {
		b.Skip("未指定性能测试片源")
	}
	b.Run("PreviewLong", func(b *testing.B) {
		for b.Loop() {
			p, e := preparePreview(context.Background(), long, media.HWAccelCPU, true)
			if e != nil {
				b.Fatal(e)
			}
			p.decoder.Close()
		}
	})
	b.Run("OpenLong", func(b *testing.B) {
		for b.Loop() {
			p, e := prepareVideo(long, media.HWAccelCPU, true)
			if e != nil {
				b.Fatal(e)
			}
			if p.warning != nil || len(p.audio.Samples) == 0 || len(p.decoder.Meta().FramePTSMS) == 0 {
				b.Fatal("片源索引或音轨不可用", p.warning)
			}
			p.decoder.Close()
		}
	})
	b.Run("Step24", func(b *testing.B) {
		for i := 0; i < b.N; i++ {
			b.StopTimer()
			v, e := media.OpenVideoWithHWAccel(path, media.HWAccelCPU)
			if e != nil {
				b.Fatal(e)
			}
			b.StartTimer()
			for j := int64(0); j < 24; j++ {
				if _, e := v.DecodeFrame(j); e != nil {
					b.Fatal(e)
				}
			}
			v.Close()
		}
	})
	b.Run("Stream96", func(b *testing.B) {
		v, e := media.OpenVideoWithHWAccel(path, media.HWAccelCPU)
		if e != nil {
			b.Fatal(e)
		}
		defer v.Close()
		for b.Loop() {
			s, e := v.OpenStream(0)
			if e != nil {
				b.Fatal(e)
			}
			for range 96 {
				if _, e := s.NextFrame(); e != nil {
					b.Fatal(e)
				}
			}
			s.Close()
		}
	})
}

func BenchmarkSubtitlePath(b *testing.B) {
	d := ass.SampleDocument()
	for i := len(d.Events); i < 5000; i++ {
		e := d.Events[0].Clone()
		e.ID = ass.NewEventID()
		e.StartMS = int64(i * 3000)
		e.EndMS = e.StartMS + 2400
		d.Events = append(d.Events, e)
	}
	doc, err := ass.Parse(bytes.NewBufferString(d.String()))
	if err != nil {
		b.Fatal(err)
	}
	b.Run("LiveEdit5k", func(b *testing.B) {
		s := NewStoreWithDataDir(b.TempDir())
		defer s.Close()
		s.Doc = doc.Clone()
		s.RefreshDerived()
		s.SelectEvent(s.Doc.Events[len(s.Doc.Events)-1].ID)
		text := [2]string{"正在输入", "正在输入字幕"}
		i := 0
		for b.Loop() {
			s.PreviewActiveTextLive(text[i])
			i = 1 - i
		}
	})
	b.Run("EditSnapshot5k", func(b *testing.B) {
		for b.Loop() {
			_ = doc.Clone()
		}
	})
	b.Run("Write5k", func(b *testing.B) {
		for b.Loop() {
			if err := doc.Write(io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
	doc.BumpVersion()
	b.Run("WriteEdited5k", func(b *testing.B) {
		for b.Loop() {
			if err := doc.Write(io.Discard); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("Batch5k", func(b *testing.B) {
		opt := BatchExportOptions{OutDir: b.TempDir(), ExportASS: true, ExportSRT: true, ExportVTT: true, Res1080p: true}
		for b.Loop() {
			r, e := RunBatchExport(doc, opt)
			if e != nil || r.TotalFiles != 3 {
				b.Fatal(e)
			}
		}
	})
	b.Run("SUP1080", func(b *testing.B) {
		r := media.NewASSRenderer(1920, 1080)
		defer r.Close()
		sample := ass.SampleDocument()
		sample.Events = sample.Events[:4]
		for b.Loop() {
			_, rep, e := pgs.EncodeDocument(sample, r, nil, pgs.DefaultScenaristDirectOptions())
			if e != nil || !rep.Passed {
				b.Fatal(e, rep)
			}
		}
	})
}

func TestProgressiveVideoDrop(t *testing.T) {
	exe, _ := os.Executable()
	base := filepath.Dir(exe)
	ffmpeg := media.MediaToolPath(base, "ffmpeg")
	if ffmpeg == "" || media.MediaToolPath(base, "ffprobe") == "" {
		t.Skip("需要 FFmpeg 和 FFprobe")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "带音轨 电影.mp4")
	cmd := exec.Command(ffmpeg, "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24000/1001:duration=3", "-f", "lavfi", "-i", "sine=duration=3", "-c:v", "libx264", "-c:a", "aac", path)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	s := NewStoreWithDataDir(dir)
	tester := ui.NewTester(func() { s.AttachUIContext(ui.Current()) }, 800, 600)
	defer tester.Close()
	defer s.Close()
	wait := func(done func() bool) {
		t.Helper()
		deadline := time.Now().Add(12 * time.Second)
		for !done() {
			if time.Now().After(deadline) {
				t.Fatalf("等待超时，当前状态 %s", s.ToastText.Peek())
			}
			time.Sleep(5 * time.Millisecond)
			tester.Frame()
		}
	}
	missing := filepath.Join(dir, "不存在.mp4")
	s.HandleDroppedFiles([]string{missing, path})
	wait(func() bool { return s.Video.Meta().Path == path })
	if s.lastYUV == nil || s.lastVideoFrame != 0 {
		t.Fatal("未先显示首帧")
	}
	s.EditText.Set("正在编辑")
	s.PreviewActiveTextLive("正在编辑")
	wait(func() bool {
		return s.HasAudio.Peek() && !s.LoadingAudio && strings.Contains(s.VideoInfoSummary.Peek(), "固定帧率")
	})
	if !s.editLiveDirty || s.EditText.Peek() != "正在编辑" {
		t.Fatal("后台更新覆盖了编辑状态")
	}
	s.StepVideoFrames(1)
	if s.CurrentMS.Peek() != 42 {
		t.Fatalf("逐帧时间 %d", s.CurrentMS.Peek())
	}
	for _, idx := range []int64{33, 5, 49, 51, 27} {
		s.CurrentMS.Set(s.Video.Meta().TimeAtFrame(idx))
		s.RefreshVideoFrame()
	}
	wait(func() bool { return s.lastVideoFrame == 27 && s.frameRequest == nil })
	s.StartPlayback()
	wait(func() bool { return s.lastVideoFrame > 27 })
	s.StopPlayback()
	s.HandleDroppedFiles([]string{missing})
	wait(func() bool { return strings.Contains(s.ToastText.Peek(), "无法打开视频") })
	if s.Video.Meta().Path != path || !s.HasAudio.Peek() {
		t.Fatal("读取失败丢失当前片源")
	}
	s.HandleDroppedFiles([]string{path})
}
