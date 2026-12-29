// SPDX-License-Identifier: GPL-3.0-or-later
// Command subforge launches the SubForge Studio native GPU desktop application
// built with Go + MyGo v1.0, targeting Windows x64 (and cross-platform MyGo hosts).
package main

import (
	"fmt"
	"log"
	"os"

	"github.com/egoist/mygo"
	mui "github.com/egoist/mygo/ui"

	"github.com/subforge/subforge/internal/app"
	"github.com/subforge/subforge/internal/ui"
)

func main() {
	store := app.NewStore()
	defer store.Close()

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:           "SubForge Studio — 现代 ASS / 大金 SUP 母版字幕工作台 (GPLv3)",
			Width:           1440,
			Height:          900,
			MinWidth:        1120,
			MinHeight:       720,
			BackgroundColor: "#FFFFFF",
			StateKey:        "subforge-main-studio",
			Content: mui.View(func() {
				ui.AppView(store)
			}),
		})

		installMenus(store, win)
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatalf("SubForge runtime error: %v", err)
	}
}

func installMenus(store *app.Store, win *mygo.Window) {
	menu := mygo.NewMenu([]*mygo.MenuItem{
		{
			Label: "文件 (File)",
			Submenu: []*mygo.MenuItem{
				{
					Label:       "打开字幕文件 (.ass / .srt / .lrc)...",
					Accelerator: "CmdOrCtrl+O",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						go func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Parent: win,
								Title:  "打开字幕文件",
								Filters: []mygo.FileFilter{
									{Name: "字幕文件", Extensions: []string{"ass", "ssa", "srt", "vtt", "lrc"}},
								},
							})
							if err == nil && len(paths) > 0 {
								p := paths[0]
								store.DispatchUI(func() {
									if oerr := store.OpenSubtitleFile(p); oerr != nil {
										store.Notify("打开字幕失败: " + oerr.Error())
									}
								})
							}
						}()
					},
				},
				{
					Label:       "打开视频片源 (.mkv / .mp4 / .m2ts)...",
					Accelerator: "CmdOrCtrl+Shift+O",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						go func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Parent: win,
								Title:  "打开视频片源",
								Filters: []mygo.FileFilter{
									{Name: "视频片源", Extensions: []string{"mkv", "mp4", "m2ts", "ts", "mov", "webm", "avi"}},
								},
							})
							if err == nil && len(paths) > 0 {
								p := paths[0]
								store.DispatchUI(func() {
									if oerr := store.HandleDroppedPath(p); oerr != nil {
										store.Notify("打开视频失败: " + oerr.Error())
									}
								})
							}
						}()
					},
				},
				{
					Label: "逆向体检外部蓝光 SUP (.sup)...",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						go func() {
							paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
								Parent: win,
								Title:  "选择外部 .sup 字幕文件进行大金合规体检",
								Filters: []mygo.FileFilter{
									{Name: "HDMV PGS SUP", Extensions: []string{"sup", "pgs"}},
								},
							})
							if err == nil && len(paths) > 0 {
								p := paths[0]
								store.DispatchUI(func() {
									if ierr := store.InspectExternalSUP(p); ierr != nil {
										store.Notify("SUP 逆向体检失败: " + ierr.Error())
									}
								})
							}
						}()
					},
				},
				mygo.Separator(),
				{
					Label:       "保存字幕文件 (.ass / .srt)...",
					Accelerator: "CmdOrCtrl+S",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						go func() {
							dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
								Parent:      win,
								Title:       "保存字幕文件",
								DefaultPath: "subforge_project.ass",
								Filters: []mygo.FileFilter{
									{Name: "ASS v4+ 字幕", Extensions: []string{"ass"}},
									{Name: "SRT 字幕", Extensions: []string{"srt"}},
								},
							})
							if err == nil && dest != "" {
								d := dest
								store.DispatchUI(func() {
									if serr := store.SaveSubtitleFile(d); serr != nil {
										store.Notify("保存失败: " + serr.Error())
									}
								})
							}
						}()
					},
				},
				{
					Label:       "导出大金母版 (.pes + .mui + .sup)",
					Accelerator: "CmdOrCtrl+Shift+E",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						if err := store.ExportScenaristBundle("exports"); err != nil {
							store.Notify("导出失败: " + err.Error())
						}
					},
				},
				mygo.Separator(),
				{
					Label:       "退出 SubForge",
					Accelerator: "CmdOrCtrl+Q",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						os.Exit(0)
					},
				},
			},
		},
		{
			Label: "编辑 (Edit)",
			Submenu: []*mygo.MenuItem{
				{
					Label:       "撤销 (Undo)",
					Accelerator: "CmdOrCtrl+Z",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.Undo()
					},
				},
				{
					Label:       "重做 (Redo)",
					Accelerator: "CmdOrCtrl+Shift+Z",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.Redo()
					},
				},
				mygo.Separator(),
				{
					Label:       "正则查找与作用域替换...",
					Accelerator: "CmdOrCtrl+F",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.FindModalOpen.Set(true)
					},
				},
				{
					Label: "ASS 样式管理器 (Style Manager)...",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.LoadStyleToEditor(store.StyleSelectedName.Peek())
						store.StyleModalOpen.Set(true)
					},
				},
				{
					Label:       "打开命令面板 (Command Palette)",
					Accelerator: "CmdOrCtrl+K",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.CommandState.Open.Set(true)
					},
				},
			},
		},
		{
			Label: "工作区 (Studios)",
			Submenu: []*mygo.MenuItem{
				{
					Label:       "1. 打轴工作台 (Timing)",
					Accelerator: "CmdOrCtrl+1",
					Click:       func(_ *mygo.MenuItem, _ *mygo.Window) { store.ActiveTab.Set(0) },
				},
				{
					Label:       "2. 排版与原生 FX 工坊 (Typeset)",
					Accelerator: "CmdOrCtrl+2",
					Click:       func(_ *mygo.MenuItem, _ *mygo.Window) { store.ActiveTab.Set(1) },
				},
				{
					Label:       "3. 大金 SUP 母版工坊 (Scenarist)",
					Accelerator: "CmdOrCtrl+3",
					Click:       func(_ *mygo.MenuItem, _ *mygo.Window) { store.ActiveTab.Set(2) },
				},
				{
					Label:       "4. 本地 ASR 转写中心 (AI ASR)",
					Accelerator: "CmdOrCtrl+4",
					Click:       func(_ *mygo.MenuItem, _ *mygo.Window) { store.ActiveTab.Set(3) },
				},
			},
		},
		{
			Label: "工具与脚本 (Tools)",
			Submenu: []*mygo.MenuItem{
				{
					Label: "⚡ 大金一键智能过水降级",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.ActiveTab.Set(2)
						store.RunScenaristCheck(true)
					},
				},
				{
					Label: "Lua Automation 4 宏脚本...",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.LuaModalOpen.Set(true)
					},
				},
				mygo.Separator(),
				{
					Label: "Sushi 声纹自动对轴",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.ApplyNativeFX("sushi")
					},
				},
				{
					Label: "assfonts 字体与字形诊断",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.ApplyNativeFX("fonts")
					},
				},
				{
					Label: "ScriptCleanup 清理冗余标签",
					Click: func(_ *mygo.MenuItem, _ *mygo.Window) {
						store.ApplyNativeFX("cleanup")
					},
				},
			},
		},
	})
	mygo.App.SetMenu(menu)
	fmt.Println("SubForge Studio initialized (GPLv3)")
}
