// SPDX-License-Identifier: GPL-3.0-or-later
// Package ui implements SubForge's minimalist modern light flat split-pane studio design system
// leveraging MyGo v1.0 GPU paint-only transitions, ContentTransition numeric rolling,
// native tooltips, popovers, context menus, floating toasts, and virtualized tables.
package ui

import (
	"time"

	s "github.com/egoist/mygo/style"
	mui "github.com/egoist/mygo/ui"
)

// Refined Modern Light Palette — pure white surfaces, neutral pearl chrome,
// architectural 1px hairlines, deep charcoal typography, restrained cobalt accent.
var (
	ColCanvas       = s.Hex("#FFFFFF") // Pure white content canvas
	ColSidebar      = s.Hex("#FAFAFB") // Neutral pearl chrome (bars, headers, secondary rails)
	ColCard         = s.Hex("#FFFFFF") // Flat borderless pane surface
	ColElevated     = s.Hex("#F4F4F6") // Soft tactile neutral control surface
	ColHover        = s.Hex("#EAECEF") // Subtle hover surface
	ColBorder       = s.Hex("#E5E7EB") // Crisp 1px architectural hairline divider
	ColBorderStrong = s.Hex("#D1D5DB") // Input / button / dialog subtle edge
	ColBorderFocus  = s.Hex("#2563EB") // Cobalt focus ring
	ColMediaWell    = s.Hex("#0F172A") // Neutral obsidian cinema matte for video frames
	ColWaveCanvas   = s.Hex("#F9FAFB") // Airy acoustic canvas for waveform & chart
	ColText         = s.Hex("#111827") // Deep charcoal primary text
	ColTextMuted    = s.Hex("#6B7280") // Calm neutral secondary text
	ColAccent       = s.Hex("#2563EB") // Restrained cobalt primary accent
	ColAccentHover  = s.Hex("#1D4ED8") // Hover cobalt
	ColAccentSoft   = s.Hex("#EFF6FF") // Whisper-soft blue tint
	ColAccentText   = s.Hex("#FFFFFF") // White on cobalt
	ColSuccess      = s.Hex("#16A34A") // Calm emerald
	ColWarning      = s.Hex("#D97706") // Warm amber
	ColDanger       = s.Hex("#DC2626") // Crisp red
	ColPurple       = s.Hex("#7C3AED") // Subtle violet
)

// Paint-only GPU micro-transitions with Oklab perceptual color interpolation & native Pose Enter/Exit.
var (
	AnimFast   = mui.Animate(&mui.Transition{Animation: mui.Animation{Duration: 115 * time.Millisecond, Ease: mui.EaseOut, Oklab: true}})
	AnimModal  = mui.Animate(&mui.Transition{Animation: mui.Animation{Duration: 165 * time.Millisecond, Ease: mui.EaseOut, Oklab: true}})
	AnimSpring = mui.Animate(&mui.Transition{Animation: mui.Smooth})
	NumRoll    = mui.ContentTransition{Numeric: true, Animation: mui.Animation{Duration: 140 * time.Millisecond, Ease: mui.EaseOut}}
)

// StudioTheme configures MyGo's native LightTheme tokens to match our refined modern light aesthetic.
func StudioTheme() *mui.Theme {
	t := mui.LightTheme()
	t.Dark = false
	t.Background = ColCanvas
	t.Surface = ColElevated
	t.SurfaceHover = ColHover
	t.SurfacePressed = ColBorderStrong
	t.Border = ColBorder
	t.BorderStrong = ColBorderStrong
	t.Text = ColText
	t.TextMuted = ColTextMuted
	t.Accent = ColAccent
	t.AccentHover = ColAccentHover
	t.AccentPressed = s.Hex("#1E40AF")
	t.AccentText = ColAccentText
	t.Success = ColSuccess
	t.Warning = ColWarning
	t.Danger = ColDanger
	t.Selection = ColAccent.Alpha(0.14)
	t.Focus = ColAccent
	t.Scrollbar = ColBorderStrong
	t.Radius = 6
	t.Spacing = 4
	t.TooltipDelay = 300 * time.Millisecond
	return t
}

// Flat, edge-to-edge studio styles with GPU paint-only hover transitions and soft elevation shadows.
var (
	StylePane = s.Of(
		s.Background(ColCanvas),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinHeight(0),
		s.MinWidth(0),
		s.Gap(0),
		s.Padding(0),
	)
	StyleInspectorPane = s.Of(
		s.Background(ColSidebar),
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.MinHeight(0),
		s.MinWidth(0),
		s.Gap(0),
		s.Padding(0),
	)
	StyleDialogSheet = s.Of(
		s.Background(ColCanvas),
		s.BorderColor(ColBorderStrong),
		s.BorderWidth(1),
		s.Radius(12),
		s.Padding(0),
		s.Gap(0),
		s.Overflow(s.Clip),
		s.Shadow(
			s.BoxShadow{Y: 16, Blur: 40, Color: s.Hex("#0F172A").Alpha(0.14)},
			s.BoxShadow{Y: 4, Blur: 12, Color: s.Hex("#0F172A").Alpha(0.06)},
		),
		s.Enter(s.Scale(0.985), s.Y(4)),
		AnimModal,
	)
	StyleInput = s.Of(
		s.Background(ColCanvas),
		s.BorderColor(ColBorderStrong),
		s.BorderWidth(1),
		s.Radius(6),
		s.FontSize(12),
		s.TextColor(ColText),
		AnimFast,
	)
	StyleMonoInput = s.Of(
		s.Background(ColCanvas),
		s.BorderColor(ColBorderStrong),
		s.BorderWidth(1),
		s.Radius(6),
		s.Font("monospace"),
		s.FontSize(12),
		s.TextColor(ColText),
		AnimFast,
	)
	StyleTitle = s.Of(
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.TextColor(ColText),
	)
	StyleSectionLabel = s.Of(
		s.FontSize(11),
		s.FontWeight(s.Semibold),
		s.TextColor(ColTextMuted),
	)
	StyleMuted = s.Of(
		s.FontSize(12),
		s.TextColor(ColTextMuted),
	)
	StyleMono = s.Of(
		s.FontSize(12),
		s.Font("monospace"),
		s.TextColor(ColText),
	)
	StyleGhostBtn = s.Of(
		s.Background(ColCanvas),
		s.BorderColor(ColBorderStrong),
		s.BorderWidth(1),
		s.Radius(6),
		s.PaddingX(10),
		s.PaddingY(5),
		s.FontSize(12),
		s.TextColor(ColText),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(ColElevated), s.BorderColor(ColBorderStrong)),
		AnimFast,
	)
	StyleFlatBtn = s.Of(
		s.Background(s.Color{}),
		s.Radius(6),
		s.PaddingX(8),
		s.PaddingY(4),
		s.FontSize(12),
		s.TextColor(ColTextMuted),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(ColElevated), s.TextColor(ColText)),
		AnimFast,
	)
	StyleAccentBtn = s.Of(
		s.Background(ColAccent),
		s.Radius(6),
		s.PaddingX(12),
		s.PaddingY(5),
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.TextColor(ColAccentText),
		s.Cursor(s.CursorPointer),
		s.Shadow(s.BoxShadow{Y: 1, Blur: 2, Color: ColAccent.Alpha(0.24)}),
		s.Hover(s.Background(ColAccentHover), s.Y(-0.5)),
		AnimFast,
	)
	StyleWarnBtn = s.Of(
		s.Background(ColWarning.Alpha(0.10)),
		s.BorderColor(ColWarning.Alpha(0.32)),
		s.BorderWidth(1),
		s.Radius(6),
		s.PaddingX(10),
		s.PaddingY(5),
		s.FontSize(12),
		s.FontWeight(s.Semibold),
		s.TextColor(ColWarning),
		s.Cursor(s.CursorPointer),
		s.Hover(s.Background(ColWarning.Alpha(0.18))),
		AnimFast,
	)
)

// HairlineH draws a crisp 1px horizontal divider spanning full width.
func HairlineH() {
	mui.Box().Style(s.Width(s.Fill), s.Height(1), s.Shrink(0), s.Background(ColBorder))
}

// HairlineV draws a crisp 1px vertical divider spanning full height.
func HairlineV() {
	mui.Box().Style(s.Width(1), s.Height(s.Fill), s.Shrink(0), s.Background(ColBorder))
}

// VSep draws a subtle 14px inline toolbar divider.
func VSep() {
	mui.Box().Style(s.Width(1), s.Height(14), s.Shrink(0), s.Background(ColBorder))
}

// Pill renders a restrained, refined status pill with smooth paint transition.
func Pill(label string, col s.Color) mui.Element {
	return mui.Box().Style(
		s.Background(col.Alpha(0.10)),
		s.Radius(999),
		s.PaddingX(8),
		s.PaddingY(2),
		AnimFast,
	).Children(func() {
		mui.Text(label).Style(s.FontSize(11), s.FontWeight(s.Medium), s.TextColor(col))
	})
}

// PaneHeader renders an airy 40px flat header bar with generous horizontal padding and a 1px bottom hairline.
func PaneHeader(title string, right func()) {
	mui.Row().Style(
		s.Width(s.Fill),
		s.Height(40),
		s.Shrink(0),
		s.Background(ColSidebar),
		s.PaddingX(16),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(10),
	).Children(func() {
		mui.Text(title).Style(StyleTitle)
		if right != nil {
			mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(right)
		}
	})
	HairlineH()
}

// SectionHeader renders a lightweight inline section title row inside flat content blocks.
func SectionHeader(title string, right func()) {
	mui.Row().Style(s.Width(s.Fill), s.Align(s.Center), s.Justify(s.SpaceBetween), s.Gap(8)).Children(func() {
		mui.Text(title).Style(StyleTitle)
		if right != nil {
			mui.Row().Style(s.Align(s.Center), s.Gap(6)).Children(right)
		}
	})
}

// DialogHeader renders a serene light header bar with generous padding and bottom hairline.
func DialogHeader(title string, right func()) {
	mui.Row().Style(
		s.Width(s.Fill),
		s.Background(ColSidebar),
		s.PaddingX(20),
		s.PaddingY(14),
		s.Align(s.Center),
		s.Justify(s.SpaceBetween),
		s.Gap(10),
	).Children(func() {
		mui.Text(title).Style(s.FontSize(13), s.FontWeight(s.Semibold), s.TextColor(ColText))
		if right != nil {
			mui.Row().Style(s.Align(s.Center), s.Gap(8)).Children(right)
		}
	})
	HairlineH()
}

// DialogFooter renders a serene light footer bar with generous padding and top hairline.
func DialogFooter[V s.AlignmentValue](justify V, content func()) {
	HairlineH()
	mui.Row().Style(
		s.Width(s.Fill),
		s.Background(ColSidebar),
		s.PaddingX(20),
		s.PaddingY(12),
		s.Align(s.Center),
		s.Justify(justify),
		s.Gap(8),
	).Children(content)
}

// MetricCell renders an airy, borderless telemetry KPI column with GPU-rolled numeric transitions
// and an optional native MyGo threshold Meter bar.
func MetricCell(label string, value any, accent s.Color) {
	mui.Column().Style(
		s.PaddingX(18),
		s.PaddingY(11),
		s.Gap(4),
		s.Grow(1),
	).Children(func() {
		mui.Text(label).Style(s.FontSize(11), s.TextColor(ColTextMuted))
		mui.Textf("%v", value).
			ContentTransition(NumRoll).
			Style(s.FontSize(15), s.FontWeight(s.Bold), s.Font("monospace"), s.TextColor(accent))
	})
}

// MetricCellWithMeter renders a KPI cell with MyGo's native paint-only threshold Meter gauge.
func MetricCellWithMeter(label string, value any, accent s.Color, current, hi float64, levels *mui.MeterLevels) {
	mui.Column().Style(
		s.PaddingX(18),
		s.PaddingY(10),
		s.Gap(4),
		s.Grow(1),
	).Children(func() {
		mui.Text(label).Style(s.FontSize(11), s.TextColor(ColTextMuted))
		mui.Textf("%v", value).
			ContentTransition(NumRoll).
			Style(s.FontSize(15), s.FontWeight(s.Bold), s.Font("monospace"), s.TextColor(accent))
		mui.Meter(current, 0, hi, levels).
			Label(label).
			Style(s.Width(s.Fill), s.Height(4), s.Radius(2), s.Background(ColElevated))
	})
}
