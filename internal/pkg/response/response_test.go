package response

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTrimToBudgetNoTrim(t *testing.T) {
	items := []string{"a", "b"}
	kept, trimmed := TrimToBudget(items, 1024)
	assert.Equal(t, items, kept)
	assert.False(t, trimmed)
}

func TestTrimToBudgetDropsTrailing(t *testing.T) {
	items := []string{"aaaa", "bbbb", "cccc", "dddd"}
	kept, trimmed := TrimToBudget(items, 15) // exactly fits ["aaaa","bbbb"]
	assert.True(t, trimmed)
	assert.Len(t, kept, 2)
	assert.Equal(t, []string{"aaaa", "bbbb"}, kept)
}

func TestTrimToBudgetEmpty(t *testing.T) {
	kept, trimmed := TrimToBudget([]string{}, 10)
	assert.Empty(t, kept)
	assert.False(t, trimmed)
}

func TestETagStableAndSensitive(t *testing.T) {
	data := []byte(`[{"type":"point"}]`)
	etag := ETag(data, int64(5), false)

	assert.Equal(t, etag, ETag(data, int64(5), false), "same inputs, same ETag")
	assert.NotEqual(t, etag, ETag(data, int64(6), false), "counter changes ETag")
	assert.NotEqual(t, etag, ETag(data, int64(5), true), "flag changes ETag")
	assert.NotEqual(t, etag, ETag([]byte(`[]`), int64(5), false), "data changes ETag")
	assert.NotEqual(t, ETag("ab", "c"), ETag("a", "bc"), "part boundaries are unambiguous")
}
