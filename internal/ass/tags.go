// SPDX-License-Identifier: GPL-3.0-or-later
package ass

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Token represents either plain dialogue text or an ASS override block {...}.
type Token struct {
	IsBlock bool
	Text    string // Plain text when !IsBlock, or raw inner content when IsBlock
	Tags    []Tag  // Parsed override tags when IsBlock
}

// Tag represents a single ASS override tag such as \pos(960,540) or \blur2.5.
type Tag struct {
	Name   string   // Tag name without leading backslash (e.g. "pos", "1c", "blur")
	Args   string   // Raw argument text (e.g. "(960,540)" or "2.5")
	Params []string // Split parameters if parenthesized
}

// knownTags ordered longest-first to disambiguate prefix matches (e.g. moves4/mover vs move, fscx/fsvp/fsc vs fs, rndx/rnd vs r).
// Includes both standard ASSv4+ and VSFilterMod extended override tags.
var knownTags = []string{
	"distort",
	"jitter", "moves3", "moves4", "movevc",
	"mover", "xbord", "ybord", "xshad", "yshad", "alpha", "iclip",
	"1img", "2img", "3img", "4img", "fscx", "fscy", "fsvp", "rndx", "rndy", "rndz",
	"bord", "shad", "blur", "move", "fade", "clip",
	"1vc", "2vc", "3vc", "4vc", "1va", "2va", "3va", "4va",
	"fsc", "frs", "rnd", "frx", "fry", "frz", "fax", "fay", "fsp", "fad", "pos", "org", "pbo",
	"1c", "2c", "3c", "4c", "1a", "2a", "3a", "4a",
	"fn", "fs", "fe", "fr", "an", "be", "kf", "ko", "kt",
	"b", "i", "u", "s", "c", "a", "k", "K", "q", "r", "t", "p", "z",
}

// ParseTokens tokenizes an ASS RawText line into text and override tag blocks.
func ParseTokens(raw string) []Token {
	var out []Token
	i := 0
	n := len(raw)
	for i < n {
		if raw[i] == '{' {
			end := strings.IndexByte(raw[i+1:], '}')
			if end >= 0 {
				inner := raw[i+1 : i+1+end]
				out = append(out, Token{
					IsBlock: true,
					Text:    inner,
					Tags:    ParseTagBlock(inner),
				})
				i = i + 2 + end
				continue
			}
		}
		next := strings.IndexByte(raw[i:], '{')
		if next < 0 {
			out = append(out, Token{Text: raw[i:]})
			break
		}
		if next > 0 {
			out = append(out, Token{Text: raw[i : i+next]})
			i += next
		} else {
			// Unclosed '{' treated as literal text
			out = append(out, Token{Text: raw[i:]})
			break
		}
	}
	return out
}

// ParseTagBlock parses the inner content of a {...} block into Tags.
// Handles parenthesized arguments (including nested \t(...) tags).
func ParseTagBlock(inner string) []Tag {
	var tags []Tag
	i := 0
	n := len(inner)
	for i < n {
		bs := strings.IndexByte(inner[i:], '\\')
		if bs < 0 {
			break
		}
		i += bs + 1
		if i >= n {
			break
		}
		name := matchTagName(inner[i:])
		if name == "" {
			// Unknown tag: read letters until next backslash or '('
			j := i
			for j < n && inner[j] != '\\' && inner[j] != '(' {
				j++
			}
			tags = append(tags, Tag{Name: inner[i:j]})
			i = j
			continue
		}
		i += len(name)
		if i < n && inner[i] == '(' {
			depth := 0
			start := i
			for i < n {
				if inner[i] == '(' {
					depth++
				} else if inner[i] == ')' {
					depth--
					if depth == 0 {
						i++
						break
					}
				}
				i++
			}
			argStr := inner[start:i]
			trimmed := strings.TrimSuffix(strings.TrimPrefix(argStr, "("), ")")
			tags = append(tags, Tag{Name: name, Args: argStr, Params: splitTopLevel(trimmed)})
		} else {
			start := i
			for i < n && inner[i] != '\\' {
				i++
			}
			argStr := inner[start:i]
			tags = append(tags, Tag{Name: name, Args: argStr})
		}
	}
	return tags
}

func matchTagName(s string) string {
	for _, k := range knownTags {
		if strings.HasPrefix(s, k) {
			// Guard against e.g. \b matching \blur (already ordered longest-first)
			return k
		}
	}
	return ""
}

func splitTopLevel(s string) []string {
	var out []string
	depth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '(':
			depth++
		case ')':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				out = append(out, strings.TrimSpace(s[start:i]))
				start = i + 1
			}
		}
	}
	if start <= len(s) {
		out = append(out, strings.TrimSpace(s[start:]))
	}
	return out
}

// SerializeTokens reconstructs an ASS RawText string from tokens.
func SerializeTokens(tokens []Token) string {
	var b strings.Builder
	for _, tok := range tokens {
		if !tok.IsBlock {
			b.WriteString(tok.Text)
			continue
		}
		if len(tok.Tags) == 0 && tok.Text != "" {
			b.WriteByte('{')
			b.WriteString(tok.Text)
			b.WriteByte('}')
			continue
		}
		b.WriteByte('{')
		for _, t := range tok.Tags {
			b.WriteByte('\\')
			b.WriteString(t.Name)
			b.WriteString(t.Args)
		}
		b.WriteByte('}')
	}
	return b.String()
}

// StripTags removes all {...} override blocks and converts \N/\n/\h for plain text inspection.
// Uses a zero-block-parse single-pass scanner (30x-100x faster than full AST tokenization).
func StripTags(raw string) string {
	if strings.IndexByte(raw, '{') < 0 && strings.IndexByte(raw, '\\') < 0 {
		return raw
	}
	var b strings.Builder
	b.Grow(len(raw))
	n := len(raw)
	for i := 0; i < n; {
		c := raw[i]
		if c == '{' {
			if end := strings.IndexByte(raw[i+1:], '}'); end >= 0 {
				i += end + 2
				continue
			}
		}
		if c == '\\' && i+1 < n {
			nxt := raw[i+1]
			switch nxt {
			case 'N', 'n':
				b.WriteByte('\n')
				i += 2
				continue
			case 'h':
				b.WriteByte(' ')
				i += 2
				continue
			}
		}
		b.WriteByte(c)
		i++
	}
	return b.String()
}

// HasAnimationTags reports whether the line uses time-varying ASS tags (\move, \t, \fad, \fade, \k/\kf/\ko).
func HasAnimationTags(raw string) bool {
	if strings.IndexByte(raw, '{') < 0 {
		return false
	}
	for _, tok := range ParseTokens(raw) {
		if !tok.IsBlock {
			continue
		}
		for _, t := range tok.Tags {
			switch t.Name {
			case "move", "moves3", "moves4", "mover", "jitter", "movevc", "t", "fad", "fade", "k", "kf", "ko", "K":
				return true
			}
		}
	}
	return false
}

// HasFadeOnlyAnimation returns true if the line's ONLY animation is \fad/\fade (ideal for PGS Palette Update).
func HasFadeOnlyAnimation(raw string) bool {
	if strings.IndexByte(raw, '{') < 0 {
		return false
	}
	hasFade := false
	for _, tok := range ParseTokens(raw) {
		if !tok.IsBlock {
			continue
		}
		for _, t := range tok.Tags {
			switch t.Name {
			case "fad", "fade":
				hasFade = true
			case "move", "moves3", "moves4", "mover", "jitter", "movevc", "t", "k", "kf", "ko", "K":
				return false
			}
		}
	}
	return hasFade
}

// HasKaraokeTags reports whether the line contains karaoke timing tags.
func HasKaraokeTags(raw string) bool {
	if strings.IndexByte(raw, '{') < 0 {
		return false
	}
	for _, tok := range ParseTokens(raw) {
		if !tok.IsBlock {
			continue
		}
		for _, t := range tok.Tags {
			if t.Name == "k" || t.Name == "kf" || t.Name == "ko" || t.Name == "K" {
				return true
			}
		}
	}
	return false
}

// ExtractPos extracts \pos(x,y) from a line if present.
func ExtractPos(raw string) (float64, float64, bool) {
	for _, tok := range ParseTokens(raw) {
		if !tok.IsBlock {
			continue
		}
		for _, t := range tok.Tags {
			if t.Name == "pos" && len(t.Params) >= 2 {
				x, err1 := strconv.ParseFloat(t.Params[0], 64)
				y, err2 := strconv.ParseFloat(t.Params[1], 64)
				if err1 == nil && err2 == nil {
					return x, y, true
				}
			}
		}
	}
	return 0, 0, false
}

// SetOrReplaceTag inserts or replaces a tag in the leading override block of raw.
func SetOrReplaceTag(raw, name, args string) string {
	tokens := ParseTokens(raw)
	if len(tokens) == 0 || !tokens[0].IsBlock {
		tokens = append([]Token{{IsBlock: true, Tags: []Tag{{Name: name, Args: args}}}}, tokens...)
		return SerializeTokens(tokens)
	}
	replaced := false
	for i := range tokens[0].Tags {
		if tokens[0].Tags[i].Name == name {
			tokens[0].Tags[i].Args = args
			replaced = true
			break
		}
	}
	if !replaced {
		tokens[0].Tags = append(tokens[0].Tags, Tag{Name: name, Args: args})
	}
	return SerializeTokens(tokens)
}

// CleanRedundantTags implements ScriptCleanup-style deduplication and merging of adjacent tag blocks.
func CleanRedundantTags(raw string) string {
	tokens := ParseTokens(raw)
	var merged []Token
	for _, tok := range tokens {
		if tok.IsBlock {
			if len(tok.Tags) == 0 && strings.TrimSpace(tok.Text) == "" {
				continue // drop empty {}
			}
			if len(merged) > 0 && merged[len(merged)-1].IsBlock && len(merged[len(merged)-1].Tags) > 0 && len(tok.Tags) > 0 {
				merged[len(merged)-1].Tags = append(merged[len(merged)-1].Tags, tok.Tags...)
				continue
			}
		}
		merged = append(merged, tok)
	}
	// Deduplicate repeatable state tags within each block (last wins, preserving \t and \k)
	for i := range merged {
		if !merged[i].IsBlock || len(merged[i].Tags) <= 1 {
			continue
		}
		seen := map[string]int{}
		var dedup []Tag
		for _, t := range merged[i].Tags {
			if t.Name == "t" || t.Name == "k" || t.Name == "kf" || t.Name == "ko" || t.Name == "K" {
				dedup = append(dedup, t)
				continue
			}
			if idx, ok := seen[t.Name]; ok {
				dedup[idx] = t
			} else {
				seen[t.Name] = len(dedup)
				dedup = append(dedup, t)
			}
		}
		merged[i].Tags = dedup
	}
	return SerializeTokens(merged)
}

// ParseASSColor parses &HAABBGGRR or &HBBGGRR& into RGBA (where a=255 is opaque).
func ParseASSColor(s string) (r, g, b, a uint8, ok bool) {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "&H")
	s = strings.TrimPrefix(s, "&h")
	s = strings.TrimSuffix(s, "&")
	if len(s) != 6 && len(s) != 8 {
		return 0, 0, 0, 255, false
	}
	val, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, 255, false
	}
	r = uint8(val & 0xFF)
	g = uint8((val >> 8) & 0xFF)
	b = uint8((val >> 16) & 0xFF)
	if len(s) == 8 {
		// In ASS, 00 is opaque and FF is transparent
		a = 255 - uint8((val>>24)&0xFF)
	} else {
		a = 255
	}
	return r, g, b, a, true
}

// FormatASSColor formats RGB into ASS override tag format &HBBGGRR&.
func FormatASSColor(r, g, b uint8) string {
	return fmt.Sprintf("&H%02X%02X%02X&", b, g, r)
}

// FormatStyleColor formats RGBA into ASS [V4+ Styles] format &HAABBGGRR.
func FormatStyleColor(r, g, b, opaqueAlpha uint8) string {
	assAlpha := 255 - opaqueAlpha
	return fmt.Sprintf("&H%02X%02X%02X%02X", assAlpha, b, g, r)
}

// InterpolateColor linearly interpolates between two RGB colors (t in [0,1]).
func InterpolateColor(r1, g1, b1, r2, g2, b2 uint8, t float64) (uint8, uint8, uint8) {
	t = math.Max(0, math.Min(1, t))
	lerp := func(a, b uint8) uint8 {
		return uint8(math.Round(float64(a) + (float64(b)-float64(a))*t))
	}
	return lerp(r1, r2), lerp(g1, g2), lerp(b1, b2)
}
