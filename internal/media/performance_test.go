package media

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/pgs"
)

func TestMissingFFmpegReportsLocalSearchPolicy(t *testing.T) {
	if exe, err := os.Executable(); err == nil && fileExists(filepath.Join(filepath.Dir(exe), "libs", "ffmpeg"+exeSuffix())) {
		t.Skip("当前使用随包工具")
	}
	t.Setenv("SUBFORGE_FFMPEG_DIR", t.TempDir())
	t.Setenv("PATH", filepath.Join(t.TempDir(), "empty"))
	if err := requireMediaTool("ffmpeg"); err == nil {
		t.Fatal("缺少 FFmpeg 时应返回明确错误")
	} else if got := err.Error(); !containsAll(got, "未找到 ffmpeg", "libs", "ffprobe") {
		t.Fatalf("错误没有说明查找策略: %s", got)
	}
	var missing *ToolNotFoundError
	if _, err := OpenVideo("未安装组件.mp4"); !errors.As(err, &missing) || missing.Name != "ffprobe" {
		t.Fatalf("未找到工具时返回 %v", err)
	}
}

func TestMediaToolSearchOrder(t *testing.T) {
	base, extra, system := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("SUBFORGE_FFMPEG_DIR", extra)
	t.Setenv("PATH", system)
	for _, dir := range []string{system, extra, base, filepath.Join(base, "libs")} {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "ffmpeg"+exeSuffix())
		if err := os.WriteFile(path, nil, 0755); err != nil {
			t.Fatal(err)
		}
		if got := MediaToolPath(base, "ffmpeg"); got != path {
			t.Fatalf("查找结果 %q，预期 %q", got, path)
		}
	}
}

func TestIndexedSeekMatchesStream(t *testing.T) {
	if mediaToolPath("ffmpeg") == "" || mediaToolPath("ffprobe") == "" {
		t.Skip("需要 FFmpeg 和 FFprobe")
	}
	for _, tc := range []struct {
		name, ext, filter string
		vfr               bool
	}{
		{"固定帧率", "mp4", "null", false},
		{"可变帧率", "mkv", "select='if(lt(n,24),1,mod(n,2))'", true},
		{"非零起点", "ts", "null", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "测试 片源."+tc.ext)
			cmd := mediaCommand(t.Context(), "ffmpeg", "-v", "error", "-f", "lavfi", "-i", "testsrc2=size=320x180:rate=24000/1001:duration=4", "-vf", tc.filter, "-fps_mode", "vfr", "-c:v", "libx264", "-g", "24", "-bf", "3", path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v %s", err, out)
			}
			v, err := OpenVideoPreview(t.Context(), path, HWAccelCPU)
			if err != nil {
				t.Fatal(err)
			}
			defer v.Close()
			if len(v.Meta().FramePTSMS) != 0 {
				t.Fatal("预览阻塞在全片扫描")
			}
			first, err := v.DecodeFrame(0)
			if err != nil {
				t.Fatal(err)
			}
			if !v.IndexFrames(t.Context()) || v.CachedFrame(0) != first {
				t.Fatal("时间码或首帧丢失")
			}
			m := v.Meta()
			if m.IsVFR != tc.vfr || len(m.FramePTSMS) < 45 || m.FramePTSMS[0] != 0 || len(m.KeyframesMS) < 2 {
				t.Fatalf("时间码不正确 %+v", m)
			}
			stream, err := v.OpenStream(0)
			if err != nil {
				t.Fatal(err)
			}
			defer stream.Close()
			frames := make([]*FrameYUV, 60)
			for i := range frames {
				frames[i], err = stream.NextFrame()
				if err != nil {
					t.Fatal(err)
				}
			}
			for _, n := range []int64{0, 1, 2, 7, 23, 24, 25, 40, 41, 40, 16, 17, 8, 44, 58} {
				got, err := v.DecodeFrame(n)
				if err != nil {
					t.Fatalf("第 %d 帧 %v", n, err)
				}
				want := frames[n]
				if m.FrameIndexAt(got.PTSMS) != n || !bytes.Equal(got.Y, want.Y) || !bytes.Equal(got.U, want.U) || !bytes.Equal(got.V, want.V) {
					t.Errorf("定位第 %d 帧与顺播不一致，时间 %d ms", n, got.PTSMS)
				}
			}
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if s, err := v.OpenStreamContext(ctx, 0); err == nil {
				s.Close()
				t.Fatal("已取消的请求仍启动解码")
			}
			v.Close()
			if _, err := v.DecodeFrame(1); !errors.Is(err, os.ErrClosed) {
				t.Fatalf("关闭后解码 %v", err)
			}
		})
	}
}

func TestLikelyVariableRateDecision(t *testing.T) {
	cfr := ffprobeJSON{}
	if err := json.Unmarshal([]byte(`{"streams":[{"codec_type":"video","r_frame_rate":"24000/1001","avg_frame_rate":"24000/1001"}]}`), &cfr); err != nil {
		t.Fatal(err)
	}
	if likelyVariableRate(cfr) {
		t.Fatal("CFR 被误判为 VFR")
	}
	cfr.Streams[0].AvgFrameRate = "25/1"
	if !likelyVariableRate(cfr) {
		t.Fatal("明显变帧率没有被识别")
	}
}

func containsAll(s string, parts ...string) bool {
	for _, part := range parts {
		if !strings.Contains(s, part) {
			return false
		}
	}
	return true
}

func TestPortableSUPCanvasIsolation(t *testing.T) {
	doc := ass.SampleDocument()
	doc.Events = doc.Events[:4]
	r := NewASSRenderer(1920, 1080)
	defer r.Close()
	pix, err := r.RenderCanvasRGBA(doc, 1600, 1920, 1080)
	if err != nil {
		t.Fatal(err)
	}
	saved := bytes.Clone(pix)
	encode := func(renderer pgs.FrameRenderer) []byte {
		sets, rep, err := pgs.EncodeDocument(doc, renderer, nil, pgs.DefaultScenaristDirectOptions())
		if err != nil || !rep.Passed {
			t.Fatalf("编码失败 %v %+v", err, rep)
		}
		var b bytes.Buffer
		if err = pgs.WriteSUP(&b, sets); err != nil {
			t.Fatal(err)
		}
		return b.Bytes()
	}
	fast := encode(r)
	if !bytes.Equal(saved, pix) {
		t.Fatal("导出修改了预览画面")
	}
	normal := encode(struct{ pgs.FrameRenderer }{r})
	if !bytes.Equal(fast, normal) {
		t.Fatal("复用画布改变了 SUP 数据")
	}
}
