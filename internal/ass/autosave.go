// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
)

// FindReplaceScope controls which part of an ASS line FindReplace targets.
type FindReplaceScope string

const (
	ScopeAll      FindReplaceScope = "all"  // RawText including override tags
	ScopeTextOnly FindReplaceScope = "text" // Only visible dialogue text, preserving all {...} tags untouched
	ScopeTagsOnly FindReplaceScope = "tags" // Only inside {...} override tag blocks
)

// FindReplaceOptions configures batch Find & Replace across an ASS Document.
type FindReplaceOptions struct {
	Pattern       string
	Replacement   string
	UseRegex      bool
	CaseSensitive bool
	Scope         FindReplaceScope
	StyleFilter   string
	TargetIDs     map[uint64]bool
}

// FindReplace executes batch plain or regex replacement across doc.Events while
// strictly respecting ScopeTextOnly / ScopeTagsOnly so ASS override tags are never corrupted.
func FindReplace(doc *Document, opt FindReplaceOptions) (changedEvents int, totalReplacements int, err error) {
	if opt.Pattern == "" {
		return 0, 0, nil
	}
	if opt.Scope == "" {
		opt.Scope = ScopeTextOnly
	}
	expr := opt.Pattern
	if !opt.UseRegex {
		expr = regexp.QuoteMeta(expr)
	}
	if !opt.CaseSensitive {
		expr = "(?i)" + expr
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return 0, 0, fmt.Errorf("invalid search pattern: %w", err)
	}

	replaceStr := func(s string) (string, int) {
		matches := re.FindAllStringIndex(s, -1)
		if len(matches) == 0 {
			return s, 0
		}
		if opt.UseRegex {
			return re.ReplaceAllString(s, opt.Replacement), len(matches)
		}
		return re.ReplaceAllLiteralString(s, opt.Replacement), len(matches)
	}

	for _, ev := range doc.Events {
		if opt.TargetIDs != nil && !opt.TargetIDs[ev.ID] {
			continue
		}
		if opt.StyleFilter != "" && ev.Style != opt.StyleFilter {
			continue
		}
		var newRaw string
		var n int
		switch opt.Scope {
		case ScopeAll:
			newRaw, n = replaceStr(ev.RawText)
		case ScopeTextOnly:
			tokens := ParseTokens(ev.RawText)
			var b strings.Builder
			for _, tok := range tokens {
				if tok.IsBlock {
					b.WriteString(SerializeTokens([]Token{tok}))
				} else {
					rep, c := replaceStr(tok.Text)
					b.WriteString(rep)
					n += c
				}
			}
			newRaw = b.String()
		case ScopeTagsOnly:
			tokens := ParseTokens(ev.RawText)
			var b strings.Builder
			for _, tok := range tokens {
				if tok.IsBlock {
					orig := SerializeTokens([]Token{tok})
					rep, c := replaceStr(orig)
					b.WriteString(rep)
					n += c
				} else {
					b.WriteString(tok.Text)
				}
			}
			newRaw = b.String()
		}
		if n > 0 && newRaw != ev.RawText {
			ev.RawText = newRaw
			changedEvents++
			totalReplacements += n
		}
	}
	return changedEvents, totalReplacements, nil
}

// AutosaveManager writes atomic crash-recovery snapshots of the active ASS document
// and retains the newest MaxBackups files.
type AutosaveManager struct {
	Dir        string
	MaxBackups int
}

func NewAutosaveManager(dir string, maxBackups int) *AutosaveManager {
	if maxBackups <= 0 {
		maxBackups = 10
	}
	return &AutosaveManager{Dir: dir, MaxBackups: maxBackups}
}

// SaveSnapshot atomically writes doc to Dir using a temp file + rename and prunes older snapshots.
func (a *AutosaveManager) SaveSnapshot(doc *Document, projectName string) (string, error) {
	if doc == nil {
		return "", fmt.Errorf("nil document")
	}
	if err := os.MkdirAll(a.Dir, 0o755); err != nil {
		return "", err
	}
	safeName := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, projectName)
	if safeName == "" {
		safeName = "untitled"
	}
	name := fmt.Sprintf("%s_%s.autosave.ass", time.Now().UTC().Format("20060102_150405.000000000"), safeName)
	dst := filepath.Join(a.Dir, name)
	tmp := dst + ".tmp"
	f, err := os.Create(tmp)
	if err != nil {
		return "", err
	}
	if err := doc.Write(f); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return "", err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	if err := os.Rename(tmp, dst); err != nil {
		_ = os.Remove(tmp)
		return "", err
	}
	a.pruneOld(safeName)
	return dst, nil
}

// RecoverLatest opens the most recent autosave snapshot in Dir, if any exists.
func (a *AutosaveManager) RecoverLatest() (*Document, string, error) {
	files := a.listSnapshots()
	if len(files) == 0 {
		return nil, "", os.ErrNotExist
	}
	latest := files[len(files)-1]
	f, err := os.Open(latest)
	if err != nil {
		return nil, "", err
	}
	defer f.Close()
	doc, err := Parse(f)
	return doc, latest, err
}

func (a *AutosaveManager) listSnapshots() []string {
	entries, err := os.ReadDir(a.Dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".autosave.ass") {
			out = append(out, filepath.Join(a.Dir, e.Name()))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, ea := os.Stat(out[i])
		b, eb := os.Stat(out[j])
		if ea != nil || eb != nil || a.ModTime().Equal(b.ModTime()) {
			return out[i] < out[j]
		}
		return a.ModTime().Before(b.ModTime())
	})
	return out
}

func (a *AutosaveManager) pruneOld(name string) {
	var files []string
	for _, p := range a.listSnapshots() {
		_, tail, ok := strings.Cut(filepath.Base(p), "_")
		if ok && strings.HasSuffix(tail, "_"+name+".autosave.ass") {
			_, key, _ := strings.Cut(tail, "_")
			if key == name+".autosave.ass" {
				files = append(files, p)
			}
		}
	}
	for len(files) > a.MaxBackups {
		_ = os.Remove(files[0])
		files = files[1:]
	}
}
