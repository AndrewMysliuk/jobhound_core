package utils

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// maxMojibakeRounds bounds the undo loop; one round covers the common single
// mis-decode ("MÃ¼nchen"), two covers a feed that was mis-decoded twice ("MÃƒÂ¼nchen").
const maxMojibakeRounds = 3

// RepairDoubleEncodedUTF8 undoes UTF-8 bytes that a feed decoded as Latin-1/Windows-1252
// before serving them, so "MÃ¼nchen" becomes "München" and "â€™" becomes "’".
//
// It is safe to call on any string: the repair is applied only when re-reading the runes
// as single bytes yields valid UTF-8, so already-correct text ("München"), pure ASCII and
// genuinely non-Latin text are returned unchanged.
func RepairDoubleEncodedUTF8(s string) string {
	if s == "" || !hasNonASCII(s) {
		return s
	}
	for range maxMojibakeRounds {
		next, ok := undoLatin1Decode(s)
		if !ok {
			break
		}
		s = next
	}
	return s
}

// undoLatin1Decode re-reads every rune of s as the byte it was decoded from and reports
// whether the result is plausible UTF-8 text. Runes outside Windows-1252 (CJK, emoji, …)
// are kept as their own UTF-8 bytes, so mixed strings are still repairable.
func undoLatin1Decode(s string) (string, bool) {
	buf := make([]byte, 0, len(s))
	changed := false
	for _, r := range s {
		switch {
		case r == utf8.RuneError:
			return s, false
		case r < 0x100:
			buf = append(buf, byte(r))
			if r > unicode.MaxASCII {
				changed = true
			}
		default:
			if b, ok := charmap.Windows1252.EncodeRune(r); ok {
				buf = append(buf, b)
				changed = true
				continue
			}
			buf = utf8.AppendRune(buf, r)
		}
	}
	if !changed {
		return s, false
	}
	out := string(buf)
	if !utf8.ValidString(out) || hasC1Control(out) {
		return s, false
	}
	return out, true
}

func hasNonASCII(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r > unicode.MaxASCII })
}

// hasC1Control reports whether s holds a C1 control (U+0080–U+009F). Those never occur in
// board text, so their appearance means the undo above mangled the string instead of fixing it.
func hasC1Control(s string) bool {
	return strings.ContainsFunc(s, func(r rune) bool { return r >= 0x80 && r <= 0x9F })
}
