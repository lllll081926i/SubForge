// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CustomTemplate represents a user-created reusable subtitle template with optional
// multi-language sample text captured directly from selected subtitle lines.
type CustomTemplate struct {
	ID              string            `json:"id"`
	Name            string            `json:"name"`
	Description     string            `json:"description"`
	StyleName       string            `json:"style_name"`
	StyleDef        *Style            `json:"style_def,omitempty"` // Full ASS [V4+ Styles] snapshot for lossless cross-project apply
	TagSnippet      string            `json:"tag_snippet"`
	RequiresMod     bool              `json:"requires_mod"`
	PrimaryColor    string            `json:"primary_color"`    // &HAABBGGRR
	OutlineColor    string            `json:"outline_color"`    // &HAABBGGRR
	Outline         float64           `json:"outline"`
	Shadow          float64           `json:"shadow"`
	FontSize        float64           `json:"font_size"`
	SampleByLang    map[string]string `json:"sample_by_lang"`   // "zh" | "en" | "ja" | "ko" | "other"
	PrimarySample   string            `json:"primary_sample"`   // Displayed on line 1 in live preview
	SecondarySample string            `json:"secondary_sample"` // Displayed on line 2 in live preview (if bilingual)
}

// CustomTemplateLibrary holds user-saved custom templates and custom multi-language
// preview texts (used across live non-destructive previews without modifying the script).
type CustomTemplateLibrary struct {
	Templates        []CustomTemplate  `json:"templates"`
	CustomPreviewTxt map[string]string `json:"custom_preview_txt"` // lang ("zh"/"en"/"ja"/"other") -> custom text
}

func NewCustomTemplateLibrary() *CustomTemplateLibrary {
	return &CustomTemplateLibrary{
		CustomPreviewTxt: map[string]string{},
	}
}

// LoadCustomTemplateLibrary loads persisted custom templates from disk (never errors if absent).
func LoadCustomTemplateLibrary(path string) *CustomTemplateLibrary {
	lib := NewCustomTemplateLibrary()
	if path == "" {
		return lib
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return lib
	}
	_ = json.Unmarshal(b, lib)
	if lib.CustomPreviewTxt == nil {
		lib.CustomPreviewTxt = map[string]string{}
	}
	return lib
}

// Save writes the custom template library atomically to path.
func (l *CustomTemplateLibrary) Save(path string) error {
	if l == nil || path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	b, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// CaptureSelectedLanguages inspects the selected subtitle lines in doc, detects each line's
// language (including splitting inline \N bilingual lines), and returns a lang -> text map.
func CaptureSelectedLanguages(doc *Document, selectedIDs map[uint64]bool) map[string]string {
	captured := map[string]string{}
	if doc == nil {
		return captured
	}
	for _, ev := range doc.Events {
		if ev.IsComment || (len(selectedIDs) > 0 && !selectedIDs[ev.ID]) {
			continue
		}
		// Handle inline bilingual lines split by \N
		parts := strings.Split(ev.RawText, `\N`)
		for _, part := range parts {
			plain := strings.TrimSpace(StripTags(part))
			if plain == "" {
				continue
			}
			lang := string(DetectLineLanguage(plain))
			if existing, ok := captured[lang]; !ok || existing == "" {
				captured[lang] = plain
			}
		}
	}
	return captured
}

// CaptureCustomTemplateFromSelection creates a new reusable CustomTemplate from the currently
// selected lines (capturing leading ASS/VSFilterMod tags, style, and detected multi-language text).
func CaptureCustomTemplateFromSelection(doc *Document, selectedIDs map[uint64]bool, name, desc string) (CustomTemplate, error) {
	if doc == nil {
		return CustomTemplate{}, fmt.Errorf("no active document")
	}
	var anchor *Event
	for _, ev := range doc.Events {
		if !ev.IsComment && (len(selectedIDs) == 0 || selectedIDs[ev.ID]) {
			anchor = ev
			break
		}
	}
	if anchor == nil {
		return CustomTemplate{}, fmt.Errorf("请先选中至少一条字幕行")
	}

	tagSnippet := ""
	if strings.HasPrefix(anchor.RawText, "{") {
		if end := strings.IndexByte(anchor.RawText, '}'); end > 0 {
			tagSnippet = anchor.RawText[:end+1]
		}
	}
	st := doc.FindStyle(anchor.Style)
	if tagSnippet == "" {
		tagSnippet = fmt.Sprintf(`{\an%d\bord%.1f\shad%.1f\1c%s}`, st.Alignment, st.Outline, st.Shadow, styleColorToInline(st.PrimaryColour))
	}

	langs := CaptureSelectedLanguages(doc, selectedIDs)
	primarySample := langs["zh"]
	secondarySample := ""
	for _, k := range []string{"en", "ja", "ko", "other"} {
		if v := langs[k]; v != "" {
			secondarySample = v
			break
		}
	}
	if primarySample == "" {
		primarySample = strings.TrimSpace(StripTags(anchor.RawText))
	}

	name = strings.TrimSpace(name)
	if name == "" {
		name = fmt.Sprintf("自定义模板 %s", time.Now().Format("15:04:05"))
	}
	desc = strings.TrimSpace(desc)
	if desc == "" {
		var langNames []string
		for _, k := range []string{"zh", "en", "ja", "ko", "other"} {
			if langs[k] != "" {
				langNames = append(langNames, LangDisplayName(LangCode(k)))
			}
		}
		if len(langNames) == 0 {
			langNames = []string{"自定义"}
		}
		desc = fmt.Sprintf("自定义模板 · 样式 %s · 含 %s 预览文本", st.Name, strings.Join(langNames, "+"))
	}

	mod := ParseVSFilterModTags(tagSnippet)
	stCopy := st
	return CustomTemplate{
		ID:              fmt.Sprintf("custom_%d", time.Now().UnixNano()),
		Name:            name,
		Description:     desc,
		StyleName:       st.Name,
		StyleDef:        &stCopy,
		TagSnippet:      tagSnippet,
		RequiresMod:     mod.HasModTags,
		PrimaryColor:    st.PrimaryColour,
		OutlineColor:    st.OutlineColour,
		Outline:         st.Outline,
		Shadow:          st.Shadow,
		FontSize:        st.Fontsize,
		SampleByLang:    langs,
		PrimarySample:   primarySample,
		SecondarySample: secondarySample,
	}, nil
}

// ApplyCustomTemplateToEvents applies a saved CustomTemplate's style and tag snippet to target events,
// auto-upserting the captured [V4+ Styles] definition if absent in doc and scaling colors to the active SDR/HDR mode.
func ApplyCustomTemplateToEvents(doc *Document, targetIDs map[uint64]bool, tpl CustomTemplate) int {
	if doc == nil {
		return 0
	}
	_, scale := DetectDocumentRange(doc)
	if scale <= 0.3 {
		scale = 1.0
	}
	if tpl.StyleDef != nil && tpl.StyleDef.Name != "" {
		hasStyle := false
		for _, s := range doc.Styles {
			if s.Name == tpl.StyleDef.Name {
				hasStyle = true
				break
			}
		}
		if !hasStyle {
			st := *tpl.StyleDef
			if scale < 0.995 {
				st.PrimaryColour = scaleASSStyleColor(st.PrimaryColour, scale)
				st.SecondaryColour = scaleASSStyleColor(st.SecondaryColour, scale)
				st.OutlineColour = scaleASSStyleColor(st.OutlineColour, scale)
				st.BackColour = scaleASSStyleColor(st.BackColour, scale)
			}
			doc.UpsertStyle(st)
		}
	}
	tag := tpl.TagSnippet
	if scale < 0.995 && tag != "" {
		tag, _ = scaleInlineColorTags(tag, scale)
	}
	applied := 0
	for _, ev := range doc.Events {
		if (targetIDs != nil && !targetIDs[ev.ID]) || ev.IsComment {
			continue
		}
		plain := strings.ReplaceAll(strings.TrimSpace(StripTags(ev.RawText)), "\n", `\N`)
		if plain == "" {
			continue
		}
		if tpl.StyleName != "" {
			ev.Style = tpl.StyleName
		}
		ev.RawText = tag + plain
		applied++
	}
	if applied > 0 {
		doc.BumpVersion()
	}
	return applied
}

// BuildCustomTemplatePreviewDoc builds an ephemeral non-destructive Document for live preview
// of a CustomTemplate under the active SDR/HDR mode.
func BuildCustomTemplatePreviewDoc(tpl CustomTemplate, activeLayout BilingualPresetID, mode DynamicRangeMode, hdrScale float64) *Document {
	if activeLayout == "" {
		activeLayout = PresetZHTopENBot
	}
	d := NewDocument(1920, 1080)
	d.Events = nil
	ApplyBilingualPreset(d, activeLayout, mode, hdrScale)
	txt := tpl.PrimarySample
	if txt == "" {
		txt = "自定义模板实时预览"
	}
	if tpl.SecondarySample != "" {
		txt += `\N` + tpl.SecondarySample
	}
	d.Events = []*Event{{ID: 1, Layer: 2, StartMS: 0, EndMS: 3000, Style: tpl.StyleName, RawText: txt}}
	ApplyCustomTemplateToEvents(d, map[uint64]bool{1: true}, tpl)
	return d
}

func styleColorToInline(assStyleCol string) string {
	r, g, b, _, ok := ParseASSColor(assStyleCol)
	if !ok {
		return "&HFFFFFF&"
	}
	return FormatASSColor(r, g, b)
}
