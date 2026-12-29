package app

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/subforge/subforge/internal/asr"
	"github.com/subforge/subforge/internal/ass"
	"github.com/subforge/subforge/internal/media"
)

func TestProjectBoundariesAndMCP(t *testing.T) {
	dir := t.TempDir()
	s := NewStoreWithDataDir(dir)
	defer s.Close()
	a := filepath.Join(dir, "旧字幕.ass")
	s.Doc.Fonts = []ass.EmbeddedFont{{FileName: "Example.ttf", Lines: []string{"!!!!"}}}
	s.Doc.Extradata[4] = "example,b"
	if err := s.SaveSubtitleFile(a); err != nil {
		t.Fatal(err)
	}
	s.RefreshDerived()
	if s.IsDirty.Peek() {
		t.Fatal("保存后重新刷新不应标为待保存")
	}
	if _, err := s.StartMCPServer("127.0.0.1:0"); err != nil {
		t.Fatal(err)
	}
	s.NewBlankProject()
	if s.ActiveFilePath.Peek() != "" || s.History.CanUndo() || len(s.Doc.Fonts) != 0 {
		t.Fatal("新工程继承旧数据")
	}
	s.UpdateActiveText("新工程对白")
	call := func(name string, args map[string]any) string {
		raw, _ := json.Marshal(args)
		v, err := s.mcpServer.CallTool(context.Background(), name, raw)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(v)
		return string(b)
	}
	if !strings.Contains(call("subforge_get_document", nil), "新工程对白") {
		t.Fatal("MCP 未绑定桌面工程")
	}
	s.ConfirmChange = func() bool { return false }
	if err := s.OpenSubtitleFile(a); err == nil || s.Doc.Events[0].RawText != "新工程对白" {
		t.Fatal("取消切换后丢失了当前字幕")
	}
	s.ConfirmChange = func() bool { return true }
	call("subforge_open_project", map[string]any{"path": a})
	if len(s.Doc.Fonts) != 1 || s.Doc.Extradata[4] != "example,b" || s.ActiveFilePath.Peek() != a {
		t.Fatal("未完整接收 MCP 工程")
	}
	s.UpdateActiveText("改过的文字")
	call("subforge_undo_redo", map[string]any{"action": "undo"})
	if s.Doc.Events[0].RawText == "改过的文字" {
		t.Fatal("无法从 MCP 撤销桌面修改")
	}
	vtt := filepath.Join(dir, "新字幕.vtt")
	if err := os.WriteFile(vtt, []byte("WEBVTT\n\n00:00:01.100 --> 00:00:02.500\n新的一行\n"), 0644); err != nil {
		t.Fatal(err)
	}
	call("subforge_open_project", map[string]any{"path": vtt})
	if len(s.Doc.Events) != 1 || s.Doc.Events[0].StartMS != 1100 || s.Doc.Events[0].RawText != "新的一行" || s.ActiveFilePath.Peek() != "" {
		t.Fatal("VTT 导入或保存目标错误")
	}
	if s.History.CanUndo() {
		t.Fatal("撤销跨工程")
	}
	call("subforge_open_project", map[string]any{"create_new": true})
	call("subforge_undo_redo", map[string]any{"action": "undo"})
	if len(s.Doc.Events) != 0 {
		t.Fatal("空工程撤销恢复了旧文件")
	}
}

func TestASRSnapSwitch(t *testing.T) {
	s := NewStoreWithDataDir(t.TempDir())
	defer s.Close()
	for _, enabled := range []bool{false, true} {
		s.ASRKeyframe.Set(enabled)
		s.ASRSegments.Set([]asr.TranscriptSegment{{StartMS: 1250, EndMS: 1580, Text: "片段"}})
		if n := s.CommitASRToDocument(); n != 1 {
			t.Fatal(n)
		}
		ev := s.Doc.Events[len(s.Doc.Events)-1]
		if enabled && ev.StartMS != 1200 || !enabled && ev.StartMS != 1250 {
			t.Fatalf("关键帧开关 %t，起点 %d", enabled, ev.StartMS)
		}
	}
}

func TestPortableChangeVideo(t *testing.T) {
	if os.Getenv("SUBFORGE_NATIVE") == "" {
		t.Skip("需要绿色版运行库")
	}
	dir := t.TempDir()
	s := NewStoreWithDataDir(dir)
	defer s.Close()
	for _, sound := range []bool{true, false} {
		base := "无音轨.mp4"
		args := []string{"-loglevel", "error", "-f", "lavfi", "-i", "color=blue:s=320x180:d=1"}
		if sound {
			base = "带音轨.mp4"
			args = append(args, "-f", "lavfi", "-i", "sine=frequency=440:duration=1")
		}
		path := filepath.Join(dir, base)
		args = append(args, "-c:v", "mpeg4", path)
		if b, err := exec.Command(filepath.Join("libs", "ffmpeg.exe"), args...).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, b)
		}
		if err := s.OpenVideoFile(path, media.HWAccelCPU); err != nil {
			t.Fatal(err)
		}
		if s.HasAudio.Peek() != sound || (s.realAudio() != nil) != sound || s.demoAudio != nil || len(s.ASRSegments.Peek()) != 0 {
			t.Fatal("切换后音轨或转写状态错误", base)
		}
		s.ASRSegments.Set([]asr.TranscriptSegment{{Text: "旧音轨"}})
	}
}

func TestEditingActions(t *testing.T) {
	s := NewStoreWithDataDir(t.TempDir())
	defer s.Close()
	s.NewBlankProject()
	s.UpdateActiveText("{\\fs40\\bord2}字幕")
	s.FlushActiveEdit()
	before := s.Doc.Events[0].RawText
	s.TSPosX.Set(128)
	s.TSPosY.Set(216)
	s.CommitPosition()
	if got := s.Doc.Events[0].RawText; got != "{\\fs40\\bord2\\pos(128,216)}字幕" {
		t.Fatal(got)
	}
	s.Undo()
	if s.Doc.Events[0].RawText != before {
		t.Fatal("撤销位置改变了样式")
	}
	version := s.Doc.Version
	s.FindQuery.Set("找不到这句")
	s.RunFindReplace()
	s.ApplyNativeFX("fonts")
	if s.Doc.Version != version || !s.History.CanRedo() {
		t.Fatal("只读操作不应新增历史或破坏重做")
	}
	s.ShiftAmount.Set("0")
	if s.RunShiftTimes() != 0 || s.Doc.Version != version {
		t.Fatal("无偏移时写入了历史")
	}
	s.ShiftUnit.Set(1)
	s.ShiftAmount.Set("1")
	s.ShiftBackward.Set(true)
	start := s.Doc.Events[0].StartMS
	if s.RunShiftTimes() != 1 || s.Doc.Events[0].StartMS >= start {
		t.Fatal("按帧提前未生效")
	}
	for k, want := range map[string][2]int64{"Q": {500, 1000}, "W": {1000, 1500}, "E": {3500, 4000}, "R": {4000, 4500}} {
		a, b := auditionRange(k, 1000, 4000)
		if [2]int64{a, b} != want {
			t.Fatal(k, a, b)
		}
	}
}
