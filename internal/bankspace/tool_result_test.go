package bankspace

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestToolResultUnicodeRedactionAndOverlappingIntervals(t *testing.T) {
	const content = "正文甲乙：13800000000，附注。"
	text, err := safeToolSpan(content, 7, 17)
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("＊", 9)+"，", text)
	_, err = safeToolSpan(content, -1, 2)
	require.Error(t, err)
	session := &ToolSession{}
	record := func(id string, left, right int) (string, error) {
		return session.recordSpan(toolSpan{Citation: Citation{Start: left, End: right, ChunkID: id, Revision: 3}})
	}
	first, err := record("a", 0, 4000)
	require.NoError(t, err)
	again, err := record("a", 0, 4000)
	require.NoError(t, err)
	require.Equal(t, first, again)
	for _, start := range []int{1000, 2000, 3000} {
		_, err = record("a", start, start+4000)
		require.NoError(t, err)
	}
	require.Equal(t, 7000, session.runes)
	_, err = record("b", 0, 4000)
	require.NoError(t, err)
	_, err = record("c", 0, 1000)
	require.NoError(t, err)
	_, err = record("d", 0, 1)
	require.ErrorIs(t, err, errToolBudget)
}
