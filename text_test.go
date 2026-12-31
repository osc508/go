package osc508

import (
	"slices"
	"strings"
	"testing"
)

func TestOneLine(t *testing.T) {
	for text, want := range map[string]string{
		"":                          "",
		"  a \n\t b  ":              "a b",
		"\x1b[1;31mred\x1b[0m text": "red text",
		"\x1b]8;;https://example.com\x1b\\link\x1b]8;;\x07": "link",
		"\x1b(Bx":               "x",
		"\x1b]never ends":       "never ends",
		"│ a ──── b │":          "a b",
		"█████░░ 50%":           "50%",
		"⠋ Loading ⠙⠥ x":        "Loading ⠙⠥ x",
		"a\u00a0\u3000b\u0007c": "a b c",
		"● on ✓":                "● on ✓",
	} {
		if got := OneLine(text); got != want {
			t.Errorf("OneLine(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestSplitText(t *testing.T) {
	r := strings.Repeat
	for _, test := range []struct {
		text string
		want []string
	}{
		{"", nil},
		{" kept  ", []string{" kept  "}},
		{r("word ", 300), []string{r("word ", 204) + "word", r("word ", 95)}},
		{r("a", 600) + "\n" + r("b b", 200), []string{r("a", 600), r("b b", 200)}},
		{"a\n" + r("bb ", 400), []string{"a\n" + r("bb ", 340) + "bb", r("bb ", 59)}},
		{"a" + r("\n", 2000), []string{"a"}},
		{r("é", 1000), []string{r("é", 512), r("é", 488)}},
		{"x" + r("é", 600), []string{"x" + r("é", 511), r("é", 89)}},
		{r("😀", 300), []string{r("😀", 256), r("😀", 44)}},
	} {
		if got := SplitText(test.text); !slices.Equal(got, test.want) {
			t.Errorf("SplitText(%q) = %q, want %q", test.text, got, test.want)
		}
	}
}

func TestSelections(t *testing.T) {
	if got := *Caret(3); got != (Selection{3, 3}) {
		t.Errorf("Caret(3) = %v", got)
	}
	const value = "a😀b"
	if got := *SelectionFromBytes(value, 1, 5); got != (Selection{1, 2}) {
		t.Errorf("SelectionFromBytes = %v", got)
	}
	if got := *SelectionFromBytes(value, -1, 99); got != (Selection{0, 3}) {
		t.Errorf("SelectionFromBytes outside the text = %v", got)
	}
	if anchor, focus := (Selection{2, 9}).Bytes(value); anchor != 5 || focus != 6 {
		t.Errorf("Bytes = %d, %d", anchor, focus)
	}
}
