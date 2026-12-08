package mfm

import (
	"bytes"
	"encoding/json"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// workFixturePath is the fixture that pins the work of the parse: the
// TypeScript port reads it and requires the same work and, under a small work
// limit, the same tree (ts/test/work.test.ts).
var workFixturePath = filepath.Join(testdataDir, "work", "work.json")

// workCase is one line of the work fixture. Limit is set for the cases parsed
// with a smaller work limit, which also record the tree.
type workCase struct {
	Input      string          `json:"input"`
	Work       int             `json:"work"`
	SimpleWork int             `json:"simpleWork"`
	Limit      *int            `json:"limit,omitempty"`
	Tree       json.RawMessage `json:"tree,omitempty"`
	SimpleTree json.RawMessage `json:"simpleTree,omitempty"`
}

// workFragments are the pieces of the work fixture inputs: every construct
// around non-ASCII text, where byte offsets and UTF-16 code units differ, and
// characters outside the BMP, which take two code units.
var workFragments = []string{
	"日本語", "あ", "ｱ", "\r", "検索", " 検索", "　検索", " [検索]", " search", "\n", "\r\n", " ", "　", "a", "abc",
	"😀", "👨‍👩‍👧", "1️⃣", "🇯🇵", "♾️", "𠀀", "\U0001F441️‍\U0001F5E8️",
	"```", "```日本\n", "```\n", "\\[", "\\]", "\\(", "\\)", "数式", "`", "<plain>", "</plain>",
	"#", "#日本語", "#タグ(かっこ)", "#「括弧」", ":", ":日本:", ":abc:", "@", "@ユーザー", "@a@例え.jp",
	"https://例え.jp/パス", "https://a.b/日本(語)", "<https://例え.jp>", "[", "]", "(", ")", "[リンク](https://例え.jp)",
	"?[リンク](https://a.b)", "<b>", "</b>", "**", "*", "_", "__", "~~", "$[x ", "$[x.a=日本 ", "<small>", "</small>",
	"<center>", "</center>", "> ", ">> ", "<i>", "</i>",
}

// workInputs returns the inputs of the work fixture.
func workInputs() []string {
	var out []string
	rng := rand.New(rand.NewPCG(4381, 1))
	for i := 0; i < 1500; i++ {
		n := 1 + rng.IntN(25)
		var b strings.Builder
		for j := 0; j < n; j++ {
			b.WriteString(workFragments[rng.IntN(len(workFragments))])
		}
		out = append(out, b.String())
	}
	// 長めの病的な入力(上限には届かない長さ)
	for _, unit := range []string{"<b>日本", "```日本\n", "#日本(「[", "\\[日本", "> <b>日本\n", "a 日本 検索 x\n", "<plain>日本", "[日本](", "😀<i>"} {
		out = append(out, strings.Repeat(unit, 200))
	}
	return out
}

// parseWork parses in with a fresh state and returns the work and the tree.
// limit replaces the work limit when it is not negative.
func parseWork(t *testing.T, in string, simple bool, limit int) (int, json.RawMessage) {
	t.Helper()
	s := newState(in, simple)
	if limit >= 0 {
		s.budget.limit = limit
	}
	tree, err := json.Marshal(nonNil(s.parseNodes(true)))
	require.NoError(t, err)
	// メモの上限はGo版とTS版で数え方が違う(Goはバイトの位置で表を作る)ので、届く入力は使わない
	require.Less(t, s.budget.memUsed, s.budget.memLimit, "the memo limit must not be reached: %q", in)
	return s.budget.used, tree
}

// buildWorkFixture computes the work fixture.
func buildWorkFixture(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	write := func(c workCase) {
		b, err := json.Marshal(c)
		require.NoError(t, err)
		buf.Write(b)
		buf.WriteByte('\n')
	}
	for i, in := range workInputs() {
		work, _ := parseWork(t, in, false, -1)
		simpleWork, _ := parseWork(t, in, true, -1)
		write(workCase{Input: in, Work: work, SimpleWork: simpleWork})
		// 一部の入力は、途中で上限に届く大きさの上限でも読み、木も残す
		if i%5 == 0 && work > 8 {
			for _, limit := range []int{work / 3, work / 2} {
				// 上限は全体の仕事量の3分の1と半分なので、fullは必ず途中で届く
				w, tree := parseWork(t, in, false, limit)
				sw, simpleTree := parseWork(t, in, true, limit)
				l := limit
				write(workCase{Input: in, Work: w, SimpleWork: sw, Limit: &l, Tree: tree, SimpleTree: simpleTree})
			}
		}
	}
	return buf.Bytes()
}

// TestWorkFixture requires testdata/work/work.json to be what the parser
// computes now. MFM_UPDATE_WORK=1 rewrites it.
func TestWorkFixture(t *testing.T) {
	got := buildWorkFixture(t)
	if os.Getenv("MFM_UPDATE_WORK") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(workFixturePath), 0o755))
		require.NoError(t, os.WriteFile(workFixturePath, got, 0o644))
	}
	want, err := os.ReadFile(workFixturePath)
	require.NoError(t, err)
	assert.True(t, bytes.Equal(want, got), "testdata/work/work.json is stale; run MFM_UPDATE_WORK=1 go test -run TestWorkFixture .")
}

// TestUTF16Len compares utf16Len with the UTF-16 encoding.
func TestUTF16Len(t *testing.T) {
	cases := []string{"", "a", "abc", "日本", "😀", "a😀b", "👨‍👩‍👧", "�", "\U0010FFFF", "é", "ｱ𠀀"}
	// 8バイトずつ数える経路と端の経路の両方を通るよう、長さと位置をずらした並びも見る
	for _, unit := range []string{"a", "é", "日", "😀", "a日😀é"} {
		for n := 1; n <= 20; n++ {
			cases = append(cases, strings.Repeat(unit, n), "x"+strings.Repeat(unit, n), "xyz"+strings.Repeat(unit, n)+"ab")
		}
	}
	for _, s := range cases {
		n := 0
		for _, r := range s {
			if r >= 0x10000 {
				n += 2
			} else {
				n++
			}
		}
		assert.Equal(t, n, utf16Len(s), "%q", s)
	}
}

// TestWorkLimitCountsUTF16Units pins the work limit to the length in UTF-16
// code units, the same formula as the TypeScript port (newBudget).
func TestWorkLimitCountsUTF16Units(t *testing.T) {
	// 日本語は3コードユニット(9バイト)、😀は2(4バイト)、abcは3
	s := newState("日本語😀abc", false)
	assert.Equal(t, workBudgetBase+workBudgetPerUnit*8, s.budget.limit)
}

// TestLineEndUnits compares lineEndUnits with a byte-by-byte search and
// utf16Len, at every start position of inputs whose newlines fall at every
// offset of the 8-byte words.
func TestLineEndUnits(t *testing.T) {
	var inputs []string
	for _, unit := range []string{"a", "日", "😀", "é", "a日😀"} {
		for n := 0; n <= 20; n++ {
			for _, nl := range []string{"\n", "\r", "\r\n", ""} {
				inputs = append(inputs, strings.Repeat(unit, n)+nl+"tail", "xy"+strings.Repeat(unit, n)+nl)
			}
		}
	}
	for _, in := range inputs {
		for pos := 0; pos <= len(in); pos++ {
			want := pos
			for want < len(in) && in[want] != '\n' && in[want] != '\r' {
				want++
			}
			e, units := lineEndUnits(in, pos)
			if e != want || units != utf16Len(in[pos:want]) {
				t.Fatalf("%q at %d: got (%d, %d), want (%d, %d)", in, pos, e, units, want, utf16Len(in[pos:want]))
			}
		}
	}
}

// TestDecodeRune compares decodeRune with utf8.DecodeRuneInString on every
// code point and on broken sequences.
func TestDecodeRune(t *testing.T) {
	check := func(s string) {
		t.Helper()
		r, n := decodeRune(s, 0)
		wr, wn := utf8.DecodeRuneInString(s)
		if r != wr || n != wn {
			t.Fatalf("%q: got (%U, %d), want (%U, %d)", s, r, n, wr, wn)
		}
	}
	for r := rune(0x80); r <= unicode.MaxRune; r++ {
		s := string(r)
		check(s)
		check(s + "a")
		check(s[:len(s)-1])
	}
	// 崩れた形: 継続バイトでない2バイト目・3バイト目、冗長な形、サロゲート、範囲外の先頭
	for _, s := range []string{"\xc2a", "\xc0\x80", "\xc1\xbf", "\xe0\x80\x80", "\xe0\x9f\xbf", "\xed\xa0\x80", "\xed\xbf\xbf", "\xe3\x81", "\xe3a\x82", "\xe3\x81a", "\x80", "\xbf", "\xf8\x88\x80\x80", "\xff"} {
		check(s)
	}
}
