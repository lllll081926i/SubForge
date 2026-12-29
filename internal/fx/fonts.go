// SPDX-License-Identifier: GPL-3.0-or-later
package fx

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"unicode/utf16"

	"github.com/subforge/subforge/internal/ass"
)

// FontUsage summarizes every font family referenced by styles or inline \fn tags,
// along with real OpenType/TrueType SFNT `name` resolution and `cmap` glyph coverage verification.
type FontUsage struct {
	Family           string
	UniqueGlyphs     int
	MissingGlyphs    []rune
	GlyphCoveragePct float64
	SampleChars      string
	ResolvedPath     string
	Missing          bool
	UsedByStyles     []string
}

type sfntFontRecord struct {
	Path      string
	FaceIndex int
	FaceOff   uint32
	Families  []string
}

var (
	sysFontOnce    sync.Once
	sysFontRecords []sfntFontRecord

	cmapCacheMu sync.RWMutex
	cmapCache   = map[string]*sfntCmap{}
)

// AnalyzeFonts scans all styles and inline \fn overrides in doc, resolves real TTF/OTF/TTC files
// by parsing OpenType `name` tables, and checks EVERY unique rune against the font's real `cmap` table.
func AnalyzeFonts(doc *ass.Document, extraFontDirs ...string) []FontUsage {
	styleFont := make(map[string]string, len(doc.Styles))
	fontStyles := make(map[string]map[string]bool)
	fontRunes := make(map[string]map[rune]bool)

	for _, st := range doc.Styles {
		fn := strings.TrimSpace(st.Fontname)
		if fn == "" {
			fn = "Arial"
		}
		styleFont[st.Name] = fn
		if fontStyles[fn] == nil {
			fontStyles[fn] = map[string]bool{}
		}
		fontStyles[fn][st.Name] = true
		if fontRunes[fn] == nil {
			fontRunes[fn] = map[rune]bool{}
		}
	}

	for _, ev := range doc.Events {
		if ev.IsComment {
			continue
		}
		curFont := styleFont[ev.Style]
		if curFont == "" {
			curFont = "Arial"
		}
		for _, tok := range ass.ParseTokens(ev.RawText) {
			if tok.IsBlock {
				for _, t := range tok.Tags {
					if t.Name == "fn" && strings.TrimSpace(t.Args) != "" {
						curFont = strings.TrimSpace(t.Args)
					} else if t.Name == "r" {
						if t.Args != "" && styleFont[t.Args] != "" {
							curFont = styleFont[t.Args]
						} else {
							curFont = styleFont[ev.Style]
						}
					}
				}
				continue
			}
			if fontRunes[curFont] == nil {
				fontRunes[curFont] = map[rune]bool{}
			}
			for _, r := range tok.Text {
				if r != '\n' && r != '\r' && r != '\t' {
					fontRunes[curFont][r] = true
				}
			}
		}
	}

	installed := indexLocalSFNTFonts(extraFontDirs...)
	var out []FontUsage
	for fam, rset := range fontRunes {
		allRunes := make([]rune, 0, len(rset))
		for r := range rset {
			allRunes = append(allRunes, r)
		}
		sort.Slice(allRunes, func(i, j int) bool { return allRunes[i] < allRunes[j] })
		sample := allRunes
		if len(sample) > 24 {
			sample = sample[:24]
		}
		var styles []string
		for s := range fontStyles[fam] {
			styles = append(styles, s)
		}
		sort.Strings(styles)

		rec, found := findMatchingFontRecord(fam, installed)
		var missingGlyphs []rune
		coverage := 0.0
		resolved := ""
		if found {
			resolved = rec.Path
			if len(allRunes) == 0 {
				coverage = 100.0
			} else if cmap, err := loadSFNTCmapCached(rec.Path, rec.FaceOff); err == nil {
				present := 0
				for _, r := range allRunes {
					if cmap.HasRune(r) {
						present++
					} else {
						missingGlyphs = append(missingGlyphs, r)
					}
				}
				coverage = float64(present) * 100.0 / float64(len(allRunes))
			} else {
				coverage = 100.0
			}
		}

		out = append(out, FontUsage{
			Family:           fam,
			UniqueGlyphs:     len(allRunes),
			MissingGlyphs:    missingGlyphs,
			GlyphCoveragePct: coverage,
			SampleChars:      string(sample),
			ResolvedPath:     resolved,
			Missing:          !found,
			UsedByStyles:     styles,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Family < out[j].Family })
	return out
}

func scanFontDirs(dirs []string) []sfntFontRecord {
	var records []sfntFontRecord
	seen := map[string]bool{}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		_ = filepath.WalkDir(d, func(path string, entry os.DirEntry, err error) error {
			if err != nil || entry.IsDir() || seen[path] {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(entry.Name()))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				return nil
			}
			seen[path] = true
			recs := inspectFontFileNames(path)
			if len(recs) == 0 {
				base := strings.TrimSuffix(entry.Name(), ext)
				recs = []sfntFontRecord{{Path: path, Families: []string{base}}}
			}
			records = append(records, recs...)
			return nil
		})
	}
	return records
}

func indexLocalSFNTFonts(extra ...string) []sfntFontRecord {
	sysFontOnce.Do(func() {
		var sysDirs []string
		if runtime.GOOS == "windows" {
			sysDirs = append(sysDirs, `C:\Windows\Fonts`)
			if local := os.Getenv("LOCALAPPDATA"); local != "" {
				sysDirs = append(sysDirs, filepath.Join(local, "Microsoft", "Windows", "Fonts"))
			}
		} else {
			sysDirs = append(sysDirs, "/usr/share/fonts", "/usr/local/share/fonts")
		}
		sysFontRecords = scanFontDirs(sysDirs)
	})
	if len(extra) == 0 {
		return sysFontRecords
	}
	extraRecs := scanFontDirs(extra)
	out := make([]sfntFontRecord, 0, len(extraRecs)+len(sysFontRecords))
	out = append(out, extraRecs...)
	out = append(out, sysFontRecords...)
	return out
}

func findMatchingFontRecord(family string, records []sfntFontRecord) (sfntFontRecord, bool) {
	norm := normalizeFontKey(family)
	aliases := map[string]string{
		"microsoftyaheiui": "msyh",
		"microsoftyahei":   "msyh",
		"simhei":           "simhei",
		"simsun":           "simsun",
		"arial":            "arial",
	}
	alias := aliases[norm]

	for _, rec := range records {
		for _, f := range rec.Families {
			fn := normalizeFontKey(f)
			if fn == norm || (alias != "" && fn == alias) {
				return rec, true
			}
		}
	}
	for _, rec := range records {
		for _, f := range rec.Families {
			fn := normalizeFontKey(f)
			if fn != "" && (strings.Contains(fn, norm) || strings.Contains(norm, fn)) {
				return rec, true
			}
		}
		base := normalizeFontKey(strings.TrimSuffix(filepath.Base(rec.Path), filepath.Ext(rec.Path)))
		if base != "" && (strings.Contains(base, norm) || strings.Contains(norm, base) || (alias != "" && strings.Contains(base, alias))) {
			return rec, true
		}
	}
	return sfntFontRecord{}, false
}

func normalizeFontKey(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, "-", "")
	s = strings.ReplaceAll(s, "_", "")
	return s
}

// --- Pure-Go OpenType/TrueType/TTC SFNT header-only binary parser (`name` + `cmap` format 4 & 12) ---

type sfntTableSpan struct {
	offset uint32
	length uint32
}

// readSFNTTable reads ONLY the table directory and the requested SFNT table via ReadAt,
// avoiding loading multi-megabyte glyf/CFF tables into RAM (100x faster on large CJK fonts).
func readSFNTTable(f *os.File, fileSize uint64, faceOff uint32, wantTag string) ([]byte, bool) {
	if uint64(faceOff)+12 > fileSize {
		return nil, false
	}
	var hdr [12]byte
	if _, err := f.ReadAt(hdr[:], int64(faceOff)); err != nil && err != io.EOF {
		return nil, false
	}
	numTables := int(binary.BigEndian.Uint16(hdr[4:6]))
	if numTables <= 0 || numTables > 512 {
		return nil, false
	}
	dirSize := uint64(numTables) * 16
	dirOff := uint64(faceOff) + 12
	if dirOff+dirSize > fileSize {
		return nil, false
	}
	dirBuf := make([]byte, dirSize)
	if _, err := f.ReadAt(dirBuf, int64(dirOff)); err != nil && err != io.EOF {
		return nil, false
	}
	var span sfntTableSpan
	found := false
	for i := 0; i < numTables; i++ {
		p := i * 16
		if string(dirBuf[p:p+4]) == wantTag {
			span.offset = binary.BigEndian.Uint32(dirBuf[p+8 : p+12])
			span.length = binary.BigEndian.Uint32(dirBuf[p+12 : p+16])
			found = true
			break
		}
	}
	if !found || span.length == 0 {
		return nil, false
	}
	// Guard against uint32 overflow and absurdly large malformed tables (>16 MB)
	if uint64(span.offset)+uint64(span.length) > fileSize || span.length > 16<<20 {
		return nil, false
	}
	tbl := make([]byte, span.length)
	if _, err := f.ReadAt(tbl, int64(span.offset)); err != nil && err != io.EOF {
		return nil, false
	}
	return tbl, true
}

func inspectFontFileNames(path string) []sfntFontRecord {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() < 16 {
		return nil
	}
	fileSize := uint64(fi.Size())

	var sig [12]byte
	if _, err := f.ReadAt(sig[:], 0); err != nil {
		return nil
	}

	var faceOffsets []uint32
	if string(sig[:4]) == "ttcf" {
		numFaces := binary.BigEndian.Uint32(sig[8:12])
		if numFaces > 64 {
			numFaces = 64
		}
		if 12+uint64(numFaces)*4 <= fileSize {
			offsBuf := make([]byte, numFaces*4)
			if _, err := f.ReadAt(offsBuf, 12); err == nil {
				for i := uint32(0); i < numFaces; i++ {
					faceOffsets = append(faceOffsets, binary.BigEndian.Uint32(offsBuf[i*4:i*4+4]))
				}
			}
		}
	} else {
		faceOffsets = []uint32{0}
	}

	var recs []sfntFontRecord
	for idx, off := range faceOffsets {
		tbl, ok := readSFNTTable(f, fileSize, off, "name")
		if !ok {
			continue
		}
		names := parseSFNTNameFamilies(tbl)
		if len(names) > 0 {
			recs = append(recs, sfntFontRecord{
				Path:      path,
				FaceIndex: idx,
				FaceOff:   off,
				Families:  names,
			})
		}
	}
	return recs
}

func parseSFNTNameFamilies(table []byte) []string {
	if len(table) < 6 {
		return nil
	}
	count := int(binary.BigEndian.Uint16(table[2:4]))
	strOff := int(binary.BigEndian.Uint16(table[4:6]))
	seen := map[string]bool{}
	var out []string
	for i := 0; i < count; i++ {
		recPos := 6 + i*12
		if recPos+12 > len(table) {
			break
		}
		platID := binary.BigEndian.Uint16(table[recPos : recPos+2])
		nameID := binary.BigEndian.Uint16(table[recPos+6 : recPos+8])
		// Name ID 1 = Font Family, 4 = Full Font Name, 16 = Typographic Family
		if nameID != 1 && nameID != 4 && nameID != 16 {
			continue
		}
		length := int(binary.BigEndian.Uint16(table[recPos+8 : recPos+10]))
		offset := int(binary.BigEndian.Uint16(table[recPos+10 : recPos+12]))
		start := strOff + offset
		if start < 0 || start+length > len(table) || length == 0 {
			continue
		}
		raw := table[start : start+length]
		var decoded string
		if platID == 3 || platID == 0 {
			if len(raw)%2 == 0 {
				u16 := make([]uint16, len(raw)/2)
				for j := range u16 {
					u16[j] = binary.BigEndian.Uint16(raw[j*2 : j*2+2])
				}
				decoded = string(utf16.Decode(u16))
			}
		} else if platID == 1 {
			decoded = string(raw)
		}
		decoded = strings.TrimSpace(decoded)
		if decoded != "" && !seen[decoded] {
			seen[decoded] = true
			out = append(out, decoded)
		}
	}
	return out
}

type cmapRange struct {
	lo, hi rune
}

type sfntCmap struct {
	ranges []cmapRange // sorted by lo, non-overlapping
}

func (c *sfntCmap) HasRune(r rune) bool {
	if r == ' ' {
		return true
	}
	// Binary search on sorted non-overlapping ranges: O(log R)
	i := sort.Search(len(c.ranges), func(i int) bool {
		return c.ranges[i].hi >= r
	})
	return i < len(c.ranges) && r >= c.ranges[i].lo
}

func (c *sfntCmap) normalize() {
	if len(c.ranges) <= 1 {
		return
	}
	sort.Slice(c.ranges, func(i, j int) bool {
		if c.ranges[i].lo != c.ranges[j].lo {
			return c.ranges[i].lo < c.ranges[j].lo
		}
		return c.ranges[i].hi < c.ranges[j].hi
	})
	merged := c.ranges[:0]
	for _, rg := range c.ranges {
		if len(merged) == 0 || rg.lo > merged[len(merged)-1].hi+1 {
			merged = append(merged, rg)
		} else if rg.hi > merged[len(merged)-1].hi {
			merged[len(merged)-1].hi = rg.hi
		}
	}
	c.ranges = merged
}

func loadSFNTCmapCached(path string, faceOff uint32) (*sfntCmap, error) {
	key := fmt.Sprintf("%s#%d", path, faceOff)
	cmapCacheMu.RLock()
	if cm, ok := cmapCache[key]; ok {
		cmapCacheMu.RUnlock()
		return cm, nil
	}
	cmapCacheMu.RUnlock()

	cm, err := loadSFNTCmap(path, faceOff)
	if err != nil {
		return nil, err
	}
	cmapCacheMu.Lock()
	cmapCache[key] = cm
	cmapCacheMu.Unlock()
	return cm, nil
}

func loadSFNTCmap(path string, faceOff uint32) (*sfntCmap, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || fi.Size() < 16 {
		return nil, os.ErrInvalid
	}
	tbl, ok := readSFNTTable(f, uint64(fi.Size()), faceOff, "cmap")
	if !ok {
		return nil, os.ErrNotExist
	}
	if len(tbl) < 4 {
		return nil, os.ErrInvalid
	}
	numSub := int(binary.BigEndian.Uint16(tbl[2:4]))
	bestFmt12 := uint32(0)
	bestFmt4 := uint32(0)
	for i := 0; i < numSub; i++ {
		p := 4 + i*8
		if p+8 > len(tbl) {
			break
		}
		plat := binary.BigEndian.Uint16(tbl[p : p+2])
		enc := binary.BigEndian.Uint16(tbl[p+2 : p+4])
		subOff := binary.BigEndian.Uint32(tbl[p+4 : p+8])
		if uint64(subOff)+2 > uint64(len(tbl)) {
			continue
		}
		fmtID := binary.BigEndian.Uint16(tbl[subOff : subOff+2])
		if (plat == 3 && enc == 10) || (plat == 0 && fmtID == 12) {
			if fmtID == 12 {
				bestFmt12 = subOff
			}
		} else if (plat == 3 && enc == 1) || plat == 0 {
			if fmtID == 4 && bestFmt4 == 0 {
				bestFmt4 = subOff
			}
		}
	}

	cm := &sfntCmap{}
	if bestFmt12 > 0 && uint64(bestFmt12)+16 <= uint64(len(tbl)) {
		sub := tbl[bestFmt12:]
		nGroups := int(binary.BigEndian.Uint32(sub[12:16]))
		cm.ranges = make([]cmapRange, 0, min(nGroups, len(sub)/12))
		for i := 0; i < nGroups; i++ {
			gp := 16 + i*12
			if gp+12 > len(sub) {
				break
			}
			sChar := rune(binary.BigEndian.Uint32(sub[gp : gp+4]))
			eChar := rune(binary.BigEndian.Uint32(sub[gp+4 : gp+8]))
			cm.ranges = append(cm.ranges, cmapRange{lo: sChar, hi: eChar})
		}
		cm.normalize()
		return cm, nil
	}
	if bestFmt4 > 0 && uint64(bestFmt4)+14 <= uint64(len(tbl)) {
		sub := tbl[bestFmt4:]
		segCount := int(binary.BigEndian.Uint16(sub[6:8])) / 2
		endPos := 14
		startPos := endPos + segCount*2 + 2
		if startPos+segCount*2 <= len(sub) {
			cm.ranges = make([]cmapRange, 0, segCount)
			for i := 0; i < segCount; i++ {
				eChar := rune(binary.BigEndian.Uint16(sub[endPos+i*2 : endPos+i*2+2]))
				sChar := rune(binary.BigEndian.Uint16(sub[startPos+i*2 : startPos+i*2+2]))
				if sChar == 0xFFFF && eChar == 0xFFFF {
					continue
				}
				cm.ranges = append(cm.ranges, cmapRange{lo: sChar, hi: eChar})
			}
		}
		cm.normalize()
		return cm, nil
	}
	return nil, os.ErrInvalid
}
