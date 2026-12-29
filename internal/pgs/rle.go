// SPDX-License-Identifier: GPL-3.0-or-later
package pgs

import (
	"encoding/binary"
	"fmt"
)

// EncodeRLE encodes an 8-bit palettized bitmap into Blu-ray HDMV PGS RLE format.
// Per BD-ROM / Scenarist BD specification, every encoded scanline must not exceed
// width + 16 bytes (including the trailing 0x00 0x00 end-of-line marker).
func EncodeRLE(pixels []byte, width, height int, strictLineCheck bool) ([]byte, error) {
	if len(pixels) < width*height {
		return nil, fmt.Errorf("pixel buffer too short: got %d, want %d", len(pixels), width*height)
	}
	out := make([]byte, 0, width*height/4+height*4)
	maxLineBytes := width + 16
	const allFF = uint64(0xFFFFFFFFFFFFFFFF)

	for y := 0; y < height; y++ {
		lineStart := len(out)
		row := pixels[y*width : (y+1)*width]
		x := 0
		for x < width {
			c := row[x]
			run := 1
			if c == TransparentPaletteID {
				// Fast 8-byte word skip across transparent margins (~70%+ of subtitle rows)
				for x+run+8 <= width && run+8 <= 16383 && binary.LittleEndian.Uint64(row[x+run:]) == allFF {
					run += 8
				}
			}
			for x+run < width && row[x+run] == c && run < 16383 {
				run++
			}
			if c == 0x00 {
				if run < 64 {
					out = append(out, 0x00, byte(run))
				} else {
					out = append(out, 0x00, byte(0x40|((run>>8)&0x3F)), byte(run&0xFF))
				}
			} else {
				switch {
				case run == 1:
					out = append(out, c)
				case run == 2:
					out = append(out, c, c)
				case run < 64:
					out = append(out, 0x00, byte(0x80|run), c)
				default:
					out = append(out, 0x00, byte(0xC0|((run>>8)&0x3F)), byte(run&0xFF), c)
				}
			}
			x += run
		}
		// End of scanline marker: 0x00 0x00
		out = append(out, 0x00, 0x00)

		lineLen := len(out) - lineStart
		if strictLineCheck && lineLen > maxLineBytes {
			return nil, fmt.Errorf("PG_RLE_LINE_OVERFLOW: scanline %d encoded to %d bytes > limit %d (width+16); ensure index 0x00 is disabled", y, lineLen, maxLineBytes)
		}
	}
	return out, nil
}

// RLEUsesIndexZero inspects a raw HDMV PGS RLE stream in O(len(data)) with ZERO allocations
// to determine whether any pixel references palette index 0x00.
func RLEUsesIndexZero(data []byte) bool {
	pos := 0
	n := len(data)
	for pos < n {
		if data[pos] != 0x00 {
			pos++
			continue
		}
		pos++
		if pos >= n {
			return false
		}
		flag := data[pos]
		pos++
		if flag == 0x00 {
			continue // End of line
		}
		switch flag & 0xC0 {
		case 0x00:
			// 1..63 pixels of color 0x00
			if flag&0x3F > 0 {
				return true
			}
		case 0x40:
			// 0..16383 pixels of color 0x00
			if pos < n && ((int(flag&0x3F)<<8)|int(data[pos])) > 0 {
				return true
			}
			pos++
		case 0x80:
			// 3..63 pixels of color data[pos]
			if pos < n && data[pos] == 0x00 {
				return true
			}
			pos++
		case 0xC0:
			// 3..16383 pixels of color data[pos+1]
			if pos+1 < n && data[pos+1] == 0x00 {
				return true
			}
			pos += 2
		}
	}
	return false
}

// DecodeRLE decodes a Blu-ray HDMV PGS RLE stream back into width*height 8-bit indices.
// Used for unit tests and live "decoded SUP preview" fidelity verification.
func DecodeRLE(data []byte, width, height int) ([]byte, error) {
	out := make([]byte, width*height)
	for i := range out {
		out[i] = TransparentPaletteID
	}
	pos := 0
	x, y := 0, 0
	for pos < len(data) && y < height {
		b := data[pos]
		pos++
		if b != 0x00 {
			if x < width {
				out[y*width+x] = b
				x++
			}
			continue
		}
		if pos >= len(data) {
			break
		}
		flag := data[pos]
		pos++
		if flag == 0x00 {
			// End of line
			x = 0
			y++
			continue
		}
		switch flag & 0xC0 {
		case 0x00:
			// 1..63 zeros
			run := int(flag & 0x3F)
			for i := 0; i < run && x < width; i++ {
				out[y*width+x] = 0x00
				x++
			}
		case 0x40:
			if pos >= len(data) {
				return nil, fmt.Errorf("truncated RLE 0x40 sequence")
			}
			run := (int(flag&0x3F) << 8) | int(data[pos])
			pos++
			for i := 0; i < run && x < width; i++ {
				out[y*width+x] = 0x00
				x++
			}
		case 0x80:
			if pos >= len(data) {
				return nil, fmt.Errorf("truncated RLE 0x80 sequence")
			}
			run := int(flag & 0x3F)
			c := data[pos]
			pos++
			for i := 0; i < run && x < width; i++ {
				out[y*width+x] = c
				x++
			}
		case 0xC0:
			if pos+1 >= len(data) {
				return nil, fmt.Errorf("truncated RLE 0xC0 sequence")
			}
			run := (int(flag&0x3F) << 8) | int(data[pos])
			c := data[pos+1]
			pos += 2
			for i := 0; i < run && x < width; i++ {
				out[y*width+x] = c
				x++
			}
		}
	}
	return out, nil
}
