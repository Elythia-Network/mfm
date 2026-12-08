package mfm

import (
	"math/bits"
	"strings"
)

// isJSWhitespace reports whether r is removed by JavaScript's
// String.prototype.trim: the WhiteSpace and LineTerminator code points of
// ECMAScript (TAB, VT, FF, SP, NBSP, ZWNBSP, the Zs category, LF, CR, LS, PS).
//
// Goのunicode.IsSpaceと違い、U+0085 (NEL)を含まず、U+FEFF (BOM)を含む。
func isJSWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0x00A0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return 0x2000 <= r && r <= 0x200A
}

// utf16Len returns the number of UTF-16 code units of the valid UTF-8 string
// s: the length JavaScript gives the same text.
//
// 仕事量は、TS版(位置がUTF-16のコードユニット)と同じ単位で数える。Goの位置は
// バイトなので、位置の差をそのまま足すと非ASCIIの文字を多く数え、上限に届く位置が
// TS版とずれる。バイト数から継続バイト(10xxxxxx)を引き、4バイトの文字の先頭
// (11110xxx)はサロゲートの対で2なので1を足す。
//
// 検索の構文の前判定などで行ごとに呼ぶので、8バイトずつまとめて数える(1バイトずつ
// 数えると、地の文の多い本文で解析が2割ほど遅くなった)。
func utf16Len(s string) int {
	n := len(s)
	i := 0
	for ; i+8 <= len(s); i += 8 {
		w := uint64(s[i]) | uint64(s[i+1])<<8 | uint64(s[i+2])<<16 | uint64(s[i+3])<<24 |
			uint64(s[i+4])<<32 | uint64(s[i+5])<<40 | uint64(s[i+6])<<48 | uint64(s[i+7])<<56
		const hi = 0x8080808080808080
		if w&hi == 0 {
			continue
		}
		// 各バイトの最上位ビットの位置に、そのバイトの第6・第5・第4ビットを順に重ねる
		cont := w &^ (w << 1) & hi
		lead4 := w & (w << 1) & (w << 2) & (w << 3) & hi
		n += bits.OnesCount64(lead4) - bits.OnesCount64(cont)
	}
	for ; i < len(s); i++ {
		c := s[i]
		if c&0xc0 == 0x80 {
			n--
		}
		if c >= 0xf0 {
			n++
		}
	}
	return n
}

// jsTrim trims s exactly like JavaScript's String.prototype.trim.
func jsTrim(s string) string { return strings.TrimFunc(s, isJSWhitespace) }
