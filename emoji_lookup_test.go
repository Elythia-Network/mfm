package mfm

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParser_HasEmoji checks the shared cases of testdata/emoji/lookup.json,
// which the TypeScript port reads too.
func TestParser_HasEmoji(t *testing.T) {
	raw, err := os.ReadFile("testdata/emoji/lookup.json")
	require.NoError(t, err)
	var file struct {
		Known []string `json:"known"`
		Cases []struct {
			Name    string `json:"name"`
			Input   string `json:"input"`
			Options struct {
				Parser string `json:"parser"`
			} `json:"options"`
			Output json.RawMessage `json:"output"`
		} `json:"cases"`
	}
	require.NoError(t, json.Unmarshal(raw, &file))
	require.GreaterOrEqual(t, len(file.Cases), 60)
	p := Parser{HasEmoji: func(name string) bool { return slices.Contains(file.Known, name) }}
	for _, c := range file.Cases {
		t.Run(c.Name, func(t *testing.T) {
			parse := p.Parse
			if c.Options.Parser == "simple" {
				parse = p.ParseSimple
			}
			got, err := json.Marshal(parse(c.Input))
			require.NoError(t, err)
			assert.JSONEq(t, string(c.Output), string(got), "input: %q", c.Input)
		})
	}
}

// The option changes nothing unless it is set, and a lookup that knows no name
// gives the same trees as none.
func TestParser_ZeroValueMatchesTheFunctions(t *testing.T) {
	none := Parser{HasEmoji: func(string) bool { return false }}
	for _, in := range []string{":blob:abc", "> :blob:1\n**:a:b**", ":blob: x", "12:34:56", "\xff:blob:a", ""} {
		assert.Equal(t, Parse(in), Parser{}.Parse(in), in)
		assert.Equal(t, Parse(in), none.Parse(in), in)
		assert.Equal(t, ParseSimple(in), Parser{}.ParseSimple(in), in)
		assert.Equal(t, ParseSimple(in), none.ParseSimple(in), in)
	}
}

func TestParser_CollectEmojiCodes(t *testing.T) {
	p := Parser{HasEmoji: func(name string) bool { return name == "blob" }}
	assert.Equal(t, []string{"blob", "cat"}, p.CollectEmojiCodes(":blob:a :memo:b", ":cat: :blob:"))
	assert.Equal(t, []string{"cat", "blob"}, CollectEmojiCodes(":blob:a :memo:b", ":cat: :blob:"))
}

// An emoji read with the lookup can turn the text after it into a URL, whose
// "#" is then not a hashtag.
func TestParser_CollectHashtags(t *testing.T) {
	p := Parser{HasEmoji: func(name string) bool { return name == "blob" }}
	assert.Equal(t, []string{"b"}, p.CollectHashtags(":blob:https://example.com/#a", "#b"))
	assert.Equal(t, []string{"a", "b"}, CollectHashtags(":blob:https://example.com/#a", "#b"))
}
