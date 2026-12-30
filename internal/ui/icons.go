package ui

import (
	"embed"
	"strings"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

//go:embed lucide/*.svg
var iconFiles embed.FS

// 启动时解析一次。图标继承控件的前景色，随主题和按钮状态变化。
var icons = loadIcons()

func loadIcons() map[string]*mui.SVG {
	files, err := iconFiles.ReadDir("lucide")
	if err != nil {
		panic(err)
	}
	result := make(map[string]*mui.SVG, len(files))
	for _, file := range files {
		data, err := iconFiles.ReadFile("lucide/" + file.Name())
		if err != nil {
			panic(err)
		}
		result[strings.TrimSuffix(file.Name(), ".svg")] = mui.MustParseSVG(data)
	}
	return result
}

// 菜单复用同一份 SVG，预先生成可随选中状态着色的模板图标。
var menuIcons = func() map[string]*mygo.MenuIcon {
	result := make(map[string]*mygo.MenuIcon)
	for _, name := range []string{"captions", "plus", "file-video", "file-input", "file-output", "save", "step-back", "step-forward", "minus", "undo-2", "redo-2", "layout-panel-top", "keyboard", "x", "trash-2", "scissors", "copy", "play"} {
		icon, err := mygo.NewMenuIconSVG(icons[name], true)
		if err != nil {
			panic(err)
		}
		result[name] = icon
	}
	return result
}()

func glyph(name string, size float32) mui.Element {
	icon := icons[name]
	if icon == nil {
		panic("缺少图标 " + name)
	}
	return mui.Icon(icon).Style(s.Width(size), s.Height(size), s.Shrink(0))
}

func iconButton(icon, label string) mui.Element {
	return mui.Button("").Label(label).Tooltip(label).Style(StyleFlatBtn, s.Width(29), s.Height(28), s.Padding(0), s.TextColor(ColToolText)).Children(func() {
		glyph(icon, 16)
	})
}

func actionButton(icon, label string) mui.Element {
	return mui.Button("").Label(label).Style(s.Gap(5)).Children(func() {
		glyph(icon, 15)
		mui.Text(label).Style(s.NoWrap(true))
	})
}

func menuButton(label string, build func(*mui.Menu)) mui.Element {
	return mui.Button("").Label(label).Style(s.Gap(5)).Children(func() {
		mui.Text(label).Style(s.NoWrap(true))
		glyph("chevron-down", 14)
	}).PopoverMenuButton(build)
}

func studioMark() {
	mui.Box().Style(s.Width(28), s.Height(28), s.Radius(8), s.Background(ColAccent), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
		glyph("captions", 24).Style(s.TextColor(ColAccentText))
	})
}

type modeOption[T comparable] struct {
	value T
	icon  string
	name  string
}

// 固定顺序切换，保留同一个按钮和键盘焦点。提示同时说明当前状态和下一步。
func cycleButton[T comparable](label string, options []modeOption[T], get func() T, set func(T), showName bool) mui.Element {
	index := mui.NewMemo(func() int {
		value := get()
		for i, option := range options {
			if option.value == value {
				return i
			}
		}
		return 0
	})
	next := func(i int) modeOption[T] { return options[(i+1)%len(options)] }
	btn := mui.Button("").Label(func() string { return label + " · " + options[index.Get()].name }).
		Tooltip(func() string {
			i := index.Get()
			return label + " · " + options[i].name + "，点击切换到" + next(i).name
		}).
		Style(StyleFlatBtn, s.Height(26), s.Gap(5), s.TextColor(ColToolText)).
		OnClick(func() { set(next(index.Peek()).value) })
	if !showName {
		btn.Style(s.Width(28), s.Padding(0))
	}
	btn.Children(func() {
		mui.Icon(func() *mui.SVG { return icons[options[index.Get()].icon] }).Style(s.Width(16), s.Height(16)).ContentTransition(mui.ContentTransition{})
		if showName {
			mui.Text(func() string { return options[index.Get()].name }).Style(s.NoWrap(true))
		}
	})
	return btn
}

func toggleIcon(icon, label string, on *mui.Signal[bool]) {
	iconButton(icon, label).Checked(on).Style(s.Checked(s.Background(ColAccentSoft), s.TextColor(ColAccent))).Tooltip(func() string {
		if on.Get() {
			return label + " · 已开启，点击关闭"
		}
		return label + " · 已关闭，点击开启"
	}).OnClick(func() { on.Set(!on.Peek()) })
}
