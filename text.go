package osc508

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

var escapes = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|[\\]PX^_][^\x07\x1b]*(?:\x07|\x1b\\\\)|[ -/]*[0-~])")

// OneLine is text as one line, for a label. It takes out what only means
// something to the eye: colors and other escape sequences, box drawing and
// blocks, a braille pattern on its own, which is a frame of a spinner, and the
// spaces and line breaks that line things up.
func OneLine(text string) string {
	if strings.Contains(text, "\x1b") {
		text = escapes.ReplaceAllLiteralString(text, "")
	}
	words := strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r) || (r >= 0x2500 && r <= 0x259f)
	})
	kept := words[:0]
	for _, word := range words {
		if r, size := utf8.DecodeRuneInString(word); size < len(word) || r < 0x2800 || r > 0x28ff {
			kept = append(kept, word)
		}
	}
	return strings.Join(kept, " ")
}

// SplitText splits text into parts that each fit into one label or one
// announcement, which are cut off otherwise. It splits at line ends or spaces if
// it can, and drops the spaces there. Empty text has no parts.
func SplitText(text string) []string {
	const spaces = "\t\n\v\f\r "
	var parts []string
	text = strings.ToValidUTF8(text, "\uFFFD")
	for len(text) > maxText {
		end := maxText
		for !utf8.RuneStart(text[end]) {
			end--
		}
		cut := end
		if !strings.Contains(spaces, text[end:end+1]) {
			if line := strings.LastIndexByte(text[:end], '\n'); line >= maxText/2 {
				cut = line
			} else if space := strings.LastIndexAny(text[:end], spaces); space >= 0 {
				cut = space
			}
		}
		if part := strings.TrimRight(text[:cut], spaces); part != "" {
			parts = append(parts, part)
		}
		text = strings.TrimLeft(text[cut:], spaces)
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}
