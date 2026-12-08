package mfm

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// parseRun is the result of one parse for the comparison of plain runs.
type parseRun struct {
	tree string
	work int
}

// parseForRuns parses in with the fast paths (plain runs and the line-end
// check of trySearch) on or off and returns the result and
// the number of nodes the top-level loop read before merging the text. Limits
// that are not negative replace the work budget and the memo storage bound.
func parseForRuns(t *testing.T, in string, simple bool, nestLimit, workLimit, memLimit int, runs bool) (parseRun, int) {
	t.Helper()
	// 地の文のまとめ読みと検索の前判定を一緒に切り替える
	savedRuns, savedGuard := plainRuns, searchGuard
	plainRuns, searchGuard = runs, runs
	defer func() { plainRuns, searchGuard = savedRuns, savedGuard }()
	s := newStateWithLimit(strings.ToValidUTF8(in, "\uFFFD"), simple, clampNestLimit(nestLimit))
	if workLimit >= 0 {
		s.budget.limit = workLimit
	}
	if memLimit >= 0 {
		s.budget.memLimit = memLimit
	}
	nodes := s.parseNodes(false)
	b, err := json.Marshal(nonNil(mergeText(nodes)))
	require.NoError(t, err)
	return parseRun{tree: string(b), work: s.budget.used}, len(nodes)
}

// runsCorpus returns the inputs the comparison parses: every fixture input,
// the fuzz seeds, the pathological inputs repeated, and seeded random
// combinations of syntax fragments and plain text.
func runsCorpus(t *testing.T) []string {
	t.Helper()
	seen := map[string]bool{}
	var out []string
	add := func(s string) {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	for _, name := range fixtureNames(t) {
		for _, c := range loadFixture(t, name).Cases {
			add(c.Input)
		}
	}
	for _, s := range fuzzSeeds {
		add(s)
	}
	for _, unit := range pathologicalUnits {
		add(strings.Repeat(unit, 40))
		add(strings.Repeat("ab "+unit+" cd", 20))
	}
	rng := rand.New(rand.NewPCG(4378, 1))
	// race detectorの下では10倍ほど遅くなるので、ランダムな入力を減らす
	random := 30000
	if raceEnabled {
		random = 3000
	}
	for i := 0; i < random; i++ {
		n := 1 + rng.IntN(30)
		var b strings.Builder
		for j := 0; j < n; j++ {
			b.WriteString(runFragments[rng.IntN(len(runFragments))])
		}
		add(b.String())
	}
	return out
}

// runFragments are the pieces the random inputs are made of: every opener,
// closer and separator of the constructs, the characters plainRunEnd stops
// before, and plain text around them.
var runFragments = []string{
	"a", "abc", "xyz", "h", "ht", "http", "ttp", "https://a.b", "http://a.b/c", "?", "?[", "[", "]", "(", ")",
	"<", ">", "> ", "*", "**", "***", "_", "__", "~", "~~", "`", "```", "```js\n", "\\", "\\(", "\\)", "\\[", "\\]",
	"$", "$[", "$[x ", "$[x.a=b ", "@", "@a", "@a@b.c", "#", "#a", "#タグ", ":", ":a:", "<b>", "</b>", "<i>", "</i>",
	"<s>", "</s>", "<small>", "</small>", "<center>", "</center>", "<plain>", "</plain>", "[a](https://b.c)",
	"?[a](https://b.c)", "<https://a.b>", " ", "  ", "\t", "　", "\n", "\r\n", "\r", "検索", " 検索", " search", "[検索]",
	"[search]", "SEARCH", "Search", " [search]", " [検索]", "\u3000検索", "\tsearch", " 検索\n", " search\r\n", "検索 検索", "[検索",
	"日本語", "あ", "ｱ", "1", "2", "9", "0", "1️⃣", "1⃣", "1️", "️", "⃣", "‍",
	"😀", "👍🏽", "🇯🇵", "♾️", "♾", "\ufe0e", "´", "#\ufe0f\u20e3", "*\ufe0f\u20e3", "#\u20e3", "©", "®", "‼", "〰", "1a", "a1", ".", ",", "!", "'", "\"", "/", "=", "+", "|", "-",
}

// TestPlainRuns_SameTreeAndWork parses every input of the corpus with and
// without reading plain text at once, and requires the same tree and the same
// work: reading a run must be indistinguishable from reading its characters
// one at a time.
func TestPlainRuns_SameTreeAndWork(t *testing.T) {
	corpus := runsCorpus(t)
	require.Greater(t, len(corpus), 14000, "the corpus came out too small")
	merged := 0
	for _, in := range corpus {
		for _, simple := range []bool{false, true} {
			for _, limit := range []int{defaultNestLimit, 0, 1, 2, 5} {
				if simple && limit != defaultNestLimit {
					continue
				}
				on, onNodes := parseForRuns(t, in, simple, limit, -1, -1, true)
				off, offNodes := parseForRuns(t, in, simple, limit, -1, -1, false)
				if !assert.Equal(t, off, on, "simple=%v nestLimit=%d input=%q", simple, limit, in) {
					return
				}
				// 公開の入口(最上位のテキストを使い回すmergeTopText)も同じ木を返す
				var pub []*Node
				if simple {
					pub = ParseSimple(in)
				} else {
					pub = ParseWithNestLimit(in, limit)
				}
				if b, err := json.Marshal(pub); assert.NoError(t, err) && !assert.Equal(t, on.tree, string(b), "public entry, simple=%v nestLimit=%d input=%q", simple, limit, in) {
					return
				}
				// 最上位のノードが減ったなら、どこかで地の文をまとめて読んだ
				if !simple && limit == defaultNestLimit && onNodes < offNodes {
					merged++
				}
			}
		}
	}
	// 何も伸ばさずに比べても一致してしまうので、実際にまとめて読んだ入力が十分あることを見る
	t.Logf("corpus %d, read with a run %d", len(corpus), merged)
	require.Greater(t, merged, 3000, "too few inputs were read with a run of plain text")
}

// TestPlainRuns_SameTreeWhenWorkRunsOut repeats the comparison with work
// budgets small enough to run out in the middle of the input, where the parse
// switches to reading the rest as text.
func TestPlainRuns_SameTreeWhenWorkRunsOut(t *testing.T) {
	corpus := runsCorpus(t)
	rng := rand.New(rand.NewPCG(4378, 2))
	compared := 0
	for i, in := range corpus {
		if i%7 != 0 {
			continue
		}
		for _, simple := range []bool{false, true} {
			full, _ := parseForRuns(t, in, simple, defaultNestLimit, -1, -1, false)
			if full.work < 4 {
				continue
			}
			for _, limit := range []int{0, 1, full.work / 3, full.work / 2, full.work - 1 - rng.IntN(3)} {
				on, _ := parseForRuns(t, in, simple, defaultNestLimit, limit, -1, true)
				off, _ := parseForRuns(t, in, simple, defaultNestLimit, limit, -1, false)
				if !assert.Equal(t, off, on, "simple=%v limit=%d input=%q", simple, limit, in) {
					return
				}
				compared++
			}
		}
	}
	require.Greater(t, compared, 5000)
}

// TestPlainRuns_SameTreeWhenMemoRunsOut repeats the comparison with memo
// storage bounds small enough for pathological inputs to reach them, which
// ends the work budget in the middle of the parse.
func TestPlainRuns_SameTreeWhenMemoRunsOut(t *testing.T) {
	reached := 0
	for _, unit := range pathologicalUnits {
		for _, in := range []string{strings.Repeat(unit, 300), strings.Repeat("ab "+unit+" cd", 150)} {
			for _, memLimit := range []int{1 << 10, 8 << 10, 64 << 10} {
				on, onNodes := parseForRuns(t, in, false, defaultNestLimit, -1, memLimit, true)
				off, offNodes := parseForRuns(t, in, false, defaultNestLimit, -1, memLimit, false)
				if !assert.Equal(t, off, on, "memLimit=%d input=%q", memLimit, in) {
					return
				}
				// メモの上限で打ち切られ、その前に地の文をまとめて読んでいた場合を数える
				s := newStateWithLimit(in, false, defaultNestLimit)
				s.budget.memLimit = memLimit
				s.parseNodes(false)
				if s.budget.exhausted() && s.budget.memUsed > memLimit/2 && onNodes < offNodes {
					reached++
				}
			}
		}
	}
	// 上限に届かないまま比べても意味が無いので、届いた入力が十分あることを見る
	t.Logf("reached the memo bound after a run: %d", reached)
	require.Greater(t, reached, 20)
}

// TestPlainRunEnd lists where a run of plain text stops.
func TestPlainRunEnd(t *testing.T) {
	cases := []struct {
		in    string
		end   int
		chars int
	}{
		{"", 0, 0},
		{"abc", 3, 3},
		{"日本語", 9, 3},
		{"ab cd", 5, 5},
		{"a\nb", 1, 1},
		{"a\rb", 1, 1},
		{"ab<b>", 2, 2},
		{"ab*", 2, 2},
		{"ab_", 2, 2},
		{"ab`", 2, 2},
		{"ab\\", 2, 2},
		{"ab~", 2, 2},
		{"ab$", 2, 2},
		{"ab@", 2, 2},
		{"ab#", 2, 2},
		{"ab:", 2, 2},
		{"ab[", 2, 2},
		{"ab]", 3, 3},
		// 中身の閉じや引用の印では止めない(まとめるのは最上位の行の途中だけ)
		{"ab(", 3, 3},
		{"ab)", 3, 3},
		{"ab>", 3, 3},
		// URLの始まりになり得るhだけで止める
		{"ahttp", 1, 1},
		{"ahb", 3, 3},
		{"ah", 2, 2},
		// ?[だけで止める
		{"a?[", 1, 1},
		{"a?b", 3, 3},
		{"a?", 2, 2},
		// keycapになり得る数字だけで止める
		{"a1️⃣", 1, 1},
		{"a1⃣", 1, 1},
		{"a12", 3, 3},
		{"a1", 2, 2},
		// 絵文字の先頭になり得る文字で止める
		{"a😀", 1, 1},
		{"a©", 1, 1},
		{"a♾", 1, 1},
		{"aあ", 4, 2},
	}
	for _, c := range cases {
		end, chars := plainRunEnd(c.in, 0)
		assert.Equal(t, c.end, end, "%q", c.in)
		assert.Equal(t, c.chars, chars, "%q", c.in)
	}
	// 途中から始めても同じ規則で止める
	end, chars := plainRunEnd("xx<abc*", 3)
	assert.Equal(t, 6, end)
	assert.Equal(t, 3, chars)
}

// TestConsumeText_ReadsARun checks where a failed position reads the plain
// text after it as one node: at the top level and in the simple parser, but
// not after a newline nor inside a construct, where the memo reads positions
// again.
func TestConsumeText_ReadsARun(t *testing.T) {
	read := func(s *state) (string, int) {
		t.Helper()
		n := s.parseOne()
		require.NotNil(t, n)
		require.Equal(t, NodeText, n.Type)
		return n.textValue(), s.pos
	}

	text, pos := read(newState("<abc*d", false))
	assert.Equal(t, "<abc", text)
	assert.Equal(t, 4, pos)

	text, _ = read(newState("abc:d", true))
	assert.Equal(t, "abc", text)

	text, _ = read(newState("\nabc", false))
	assert.Equal(t, "\n", text)

	// 装飾の中(深さ1以上)とリンクのラベルの中は1文字ずつ
	s := newState("abc", false)
	s.depth, s.fullDepth = 1, 1
	text, _ = read(s)
	assert.Equal(t, "a", text)
	s = newState("abc", false)
	s.inLink = true
	text, _ = read(s)
	assert.Equal(t, "a", text)

	// まとめた分も1文字ずつ読んだときと同じ仕事量を数える
	on, _ := parseForRuns(t, "abc def", false, defaultNestLimit, -1, -1, true)
	off, _ := parseForRuns(t, "abc def", false, defaultNestLimit, -1, -1, false)
	assert.Equal(t, off.work, on.work)
}

// TestDigitStopsOnlyBeforeAKeycap backs the rule of plainRunEnd for ASCII
// digits: a digit starts an emoji only when U+FE0F or U+20E3 follows it.
func TestDigitStopsOnlyBeforeAKeycap(t *testing.T) {
	for d := '0'; d <= '9'; d++ {
		for r := rune(0x20); r <= 0x10ffff; r++ {
			if r >= 0xd800 && r <= 0xdfff {
				continue
			}
			// 3文字目には、keycapの並びを続けるどの文字が来てもよいようU+20E3を置く
			in := string(d) + string(r) + "⃣"
			if r == 0xfe0f || r == 0x20e3 {
				continue
			}
			if unicodeEmojiLen(in) != 0 {
				t.Fatalf("%q starts an emoji", in)
			}
		}
		assert.NotZero(t, unicodeEmojiLen(string(d)+"️⃣"))
		assert.NotZero(t, unicodeEmojiLen(string(d)+"⃣"))
	}
}

// TestASCIIEmojiStarters backs the ASCII branch of plainRunEnd, which does not
// look at emojiFirstRunes: the ASCII characters an emoji can start with are
// #, * and the digits. The first two are in plainStop and the digits stop
// before a keycap.
func TestASCIIEmojiStarters(t *testing.T) {
	var got []rune
	for r := rune(0); r < 0x80; r++ {
		if unicode.Is(emojiFirstRunes, r) {
			got = append(got, r)
		}
	}
	assert.Equal(t, []rune("#*0123456789"), got)
	assert.True(t, plainStop['#'])
	assert.True(t, plainStop['*'])
}

// TestParse_ReturnsUnsharedNodes checks that the trees Parse returns share no
// node with other parses: changing a returned text node does not change the
// result of the next parse, including the single ASCII characters consumeChar
// shares internally.
func TestParse_ReturnsUnsharedNodes(t *testing.T) {
	// 回帰で共有のasciiTextを書き換えてしまっても、後に走るテストへ残さない
	t.Cleanup(func() {
		for c := range asciiText {
			asciiText[c].Props["text"] = string(rune(c))
		}
	})
	for _, parse := range []func(string) []*Node{Parse, ParseSimple} {
		for _, in := range []string{"a", "abc", "a**b**", "**b**a", "<", "<abc"} {
			first := parse(in)
			want, err := json.Marshal(first)
			require.NoError(t, err)
			for _, n := range first {
				if n.Type == NodeText {
					n.Props["text"] = "changed"
				}
			}
			got, err := json.Marshal(parse(in))
			require.NoError(t, err)
			assert.Equal(t, string(want), string(got), "%q", in)
		}
	}
}

// TestMergeTopText_KeepsAFreshLoneText checks that a lone text node the parse
// made is returned as it is, and that adjacent text nodes and the shared
// asciiText nodes are copied.
func TestMergeTopText_KeepsAFreshLoneText(t *testing.T) {
	fresh := Text("ab")
	bold := withChildren(NodeBold, []*Node{Text("x")})
	out := mergeTopText([]*Node{fresh, bold})
	require.Len(t, out, 2)
	assert.Same(t, fresh, out[0])
	assert.Same(t, bold, out[1])

	out = mergeTopText([]*Node{asciiText['a']})
	require.Len(t, out, 1)
	assert.NotSame(t, asciiText['a'], out[0])
	assert.Equal(t, "a", out[0].textValue())

	out = mergeTopText([]*Node{Text("a"), Text("b"), bold, Text("c")})
	require.Len(t, out, 3)
	assert.Equal(t, "ab", out[0].textValue())
	assert.Equal(t, "c", out[2].textValue())
}

// TestIsEmojiFirst compares the bitmap with emojiFirstRunes at every code
// point.
func TestIsEmojiFirst(t *testing.T) {
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if isEmojiFirst(r) != unicode.Is(emojiFirstRunes, r) {
			t.Fatalf("U+%04X: %v", r, isEmojiFirst(r))
		}
	}
	assert.False(t, isEmojiFirst(-1))
}

// TestSearchMayEndAt lists lines the line-end check of trySearch lets through
// and rejects.
func TestSearchMayEndAt(t *testing.T) {
	for in, want := range map[string]bool{
		"a 検索":            true,
		"a search":        true,
		"a SEARCH":        true,
		"a [検索]":          true,
		"a [Search]":      true,
		"a\u3000検索":       true,
		"a\tsearch":       true,
		"a\u3000[検索]":     true,
		"a\u3000[search]": true,
		"ab 検索":           true,
		"a 検索 ":           false,
		"a 検索x":           false,
		"a検索":             false,
		" 検索":             false,
		"検索":              false,
		"a [検索":           false,
		"a 検索]":           false,
		"a 検索\nb":         true,
		"a b\nc 検索":       false,
		"a b\rc 検索":       false,
		"aaaaaaaaaaaa":    false,
	} {
		s := newState(in, false)
		e := lineEndOf(in, 0)
		assert.Equal(t, want, s.searchMayEndAt(0, e), "%q", in)
	}
}

// TestLineEndOf checks that lineEndUnits stops at the first CR or LF.
func TestLineEndOf(t *testing.T) {
	assert.Equal(t, 2, lineEndOf("ab\ncd", 0))
	assert.Equal(t, 2, lineEndOf("ab\rcd\n", 0))
	assert.Equal(t, 2, lineEndOf("ab\r\ncd", 0))
	assert.Equal(t, 4, lineEndOf("abcd", 1))
	assert.Equal(t, 3, lineEndOf("a\nb\nc", 2))
	assert.Equal(t, 1, lineEndOf("a", 1))
}

// lineEndOf returns the line end lineEndUnits finds.
func lineEndOf(src string, pos int) int {
	e, _ := lineEndUnits(src, pos)
	return e
}
