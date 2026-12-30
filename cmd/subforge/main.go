// SPDX-License-Identifier: GPL-3.0-or-later
// Command subforge launches the SubForge Studio native GPU desktop application
// built with Go + MyGo v1.0, targeting Windows x64 (and cross-platform MyGo hosts).
package main

import (
	_ "embed"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ui"
)

//go:embed icon.png
var icon []byte

func main() {
	if exe, err := os.Executable(); err == nil {
		for i := 1; i < len(os.Args); i++ {
			if path, err := filepath.Abs(os.Args[i]); err == nil {
				os.Args[i] = path
			}
		}
		if _, e := os.Stat(filepath.Join(filepath.Dir(exe), "portable.flag")); e == nil {
			if err := os.Chdir(filepath.Dir(exe)); err != nil {
				log.Fatal(err)
			}
		}
	}
	store := app.NewStore()
	defer store.Close()
	ending := false
	mygo.App.OnBeforeQuit(func(e *mygo.QuitEvent) {
		ending = e.SessionEnding
		if ending && store.IsDirty.Peek() {
			_, _ = store.TriggerAutosave()
		}
	})
	mygo.App.WhenReady(func() {
		var win *mygo.Window
		store.Minimize = func() { win.Minimize() }
		store.ToggleMaximize = func() { win.ToggleMaximize() }
		store.Quit = func() { win.Close() }
		background := ui.LightCanvas
		if mode := store.Layout.Appearance.Peek(); mode == app.Dark || mode == app.System && mygo.Theme.IsDark() {
			background = ui.DarkCanvas
		}
		win = mygo.NewWindow(mygo.WindowOptions{
			Title:             "SubForge Studio",
			TitleBarStyle:     mygo.TitleBarHidden,
			HideWindowButtons: true,
			TitleBarHeight:    ui.CaptionHeight,
			Width:             1440,
			Height:            900,
			MinWidth:          1120,
			MinHeight:         720,
			BackgroundColor:   background,
			StateKey:          "subforge-main-studio",
			Content: mui.View(func() {
				ui.AppView(store)
			}),
		})

		_ = win.SetIcon(icon)
		syncMaximized := func() { store.Maximized.Set(win.IsMaximized()) }
		win.OnMaximize(syncMaximized)
		win.OnUnmaximize(syncMaximized)
		win.OnRestore(syncMaximized)
		syncMaximized()
		store.ChooseExportFolder = func() {
			dir, _ := filepath.Abs(store.BatchOutDir.Peek())
			paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: win, Title: "选择导出文件夹", DefaultPath: dir, Directory: true, CreateDirectories: true})
			if err != nil {
				store.Notify("无法打开文件夹 · " + err.Error())
				return
			}
			if len(paths) > 0 {
				store.BatchOutDir.Set(paths[0])
			}
		}
		store.ConfirmChange = func() bool { return app.ConfirmProjectChange(store) }
		win.OnClose(func(e *mygo.CloseEvent) {
			if !ending && !store.CanReplace() {
				e.PreventDefault()
			}
		})
		store.StartAutosave()
		if len(os.Args) > 1 {
			store.HandleDroppedFiles(os.Args[1:])
		} else if _, _, err := store.Autosave.RecoverLatest(); err == nil {
			store.Notify("发现自动快照，可从工程菜单恢复")
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatalf("SubForge runtime error: %v", err)
	}
}
