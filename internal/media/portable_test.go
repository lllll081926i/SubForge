package media

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/subforge/subforge/internal/ass"
	"golang.org/x/image/font/gofont/goregular"
)

func TestPortableRender(t *testing.T) {
	if os.Getenv("SUBFORGE_NATIVE") == "" {
		t.Skip("需要绿色版运行库")
	}
	doc := ass.SampleDocument()
	doc.Events = doc.Events[:1]
	doc.Events[0].RawText = "{\\an2\\1c&H0000FF&}SubForge"
	r := NewASSRenderer(640, 360)
	defer r.Close()
	if !r.IsNativeDLL() || r.IsCSRILoaded() != (runtime.GOARCH == "amd64") {
		t.Fatalf("加载 libass %v / CSRI %v", r.IsNativeDLL(), r.IsCSRILoaded())
	}
	for _, native := range []bool{false, true} {
		var b []byte
		if native {
			if !r.IsCSRILoaded() {
				continue
			}
			var ok bool
			b, ok = r.csri.RenderCanvasRGBA(doc, 1600, 640, 360)
			if !ok {
				t.Fatal("CSRI 拒绝画布")
			}
		} else {
			r.SetFilterMode(ass.FilterEngineLibassStrict)
			var err error
			b, err = r.RenderCanvasRGBA(doc, 1600, 640, 360)
			if err != nil {
				t.Fatal(err)
			}
		}
		n, red, blue, top := 0, 0, 0, 0
		for i := 0; i < len(b); i += 4 {
			if b[i+3] != 0 {
				n++
			}
			if b[i] > 120 {
				red++
				if i < 640*180*4 {
					top++
				}
			}
			if b[i+2] > 120 {
				blue++
			}
		}
		t.Log(native, n, red, blue, top)
		if n == 0 || n > 640*180 || red == 0 || blue > red || top > 0 {
			t.Error("色序、坐标或透明度错误")
		}
	}
	r.SetFilterMode(ass.FilterEngineLibassStrict)
	h := ass.NewHistory(5)
	doc.BumpVersion()
	render := func() []byte {
		pix, err := r.RenderCanvasRGBA(doc, 1600, 640, 360)
		if err != nil {
			t.Fatal(err)
		}
		return bytes.Clone(pix)
	}
	before := render()
	if err := h.Commit(doc, "更改边距", func(d *ass.Document) error {
		d.Events[0].MarginV = 300
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(before, render()) {
		t.Fatal("修改边距未刷新预览")
	}
	if _, ok := h.Undo(doc); !ok || !bytes.Equal(before, render()) {
		t.Fatal("撤销未还原预览")
	}
}

func TestSpanAndKaraokePixels(t *testing.T) {
	doc := ass.SampleDocument()
	g := NewGlyphRasterizer()
	draw := func(raw string) []byte {
		ev := doc.Events[0]
		ev.RawText = raw
		ev.StartMS = 0
		ev.EndMS = 2000
		buf := make([]byte, 960*540*4)
		if !g.RenderEventIntoCanvas(buf, 960, 540, doc, ev, 500) {
			t.Fatal("渲染失败")
		}
		return buf
	}
	if bytes.Equal(draw("{\\1c&H0000FF&}Red{\\1c&HFF0000&}Blue"), draw("{\\1c&HFF0000&}RedBlue")) {
		t.Fatal("分段颜色无效")
	}
	if bytes.Equal(draw("{\\kf10}first{\\kf190}last"), draw("{\\kf190}first{\\kf10}last")) {
		t.Fatal("音节时长无效")
	}
	var enc []byte
	var bits uint
	var acc uint32
	for _, b := range goregular.TTF {
		acc = acc<<8 | uint32(b)
		bits += 8
		for bits >= 6 {
			bits -= 6
			enc = append(enc, byte((acc>>bits)&63)+33)
		}
	}
	if bits > 0 {
		enc = append(enc, byte((acc<<(6-bits))&63)+33)
	}
	doc.Fonts = []ass.EmbeddedFont{{FileName: "StudioTest.ttf", Lines: []string{string(enc)}}}
	draw("{\\fnStudioTest}Test")
	if g.docFonts["studiotest"] == nil {
		t.Fatal("未注册内嵌字体")
	}
	doc.Fonts = nil
	draw("Test")
	if g.docFonts["studiotest"] != nil {
		t.Fatal("残留内嵌字体")
	}
}

func TestPortableVideo(t *testing.T) {
	if os.Getenv("SUBFORGE_NATIVE") == "" {
		t.Skip("需要绿色版运行库")
	}
	p := filepath.Join(t.TempDir(), "无音轨 片源.mp4")
	if b, err := exec.Command(filepath.Join("libs", "ffmpeg.exe"), "-loglevel", "error", "-f", "lavfi", "-i", "color=red:s=320x180:d=1", "-c:v", "mpeg4", p).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, b)
	}
	video, err := OpenVideo(p)
	if err != nil {
		t.Fatal(err)
	}
	defer video.Close()
	if video.Meta().Width != 320 || len(video.Meta().AudioStreams) != 0 {
		t.Fatal("媒体探测结果异常")
	}
	frame, err := video.DecodeFrame(0)
	if err != nil || frame == nil || len(frame.Y) == 0 || frame.V[0] < 200 {
		t.Fatal("视频解码失败", err)
	}
}

func TestMissingGlyphWarning(t *testing.T) {
	doc := ass.SampleDocument()
	doc.Events = doc.Events[:1]
	doc.Events[0].RawText = "{\\fnStudioTest}A\U0010ffff"
	r := &ASSRenderer{glyphs: NewGlyphRasterizer()}
	r.glyphs.AddMemoryFont("StudioTest", goregular.TTF)
	if len(r.GlyphWarnings(doc)) != 1 {
		t.Fatal("未报告缺字")
	}
	doc.Events[0].RawText = "{\\fnStudioTest}A \ufe0f"
	if len(r.GlyphWarnings(doc)) != 0 {
		t.Fatal("不应将变体选择符视作可见字符")
	}
}
