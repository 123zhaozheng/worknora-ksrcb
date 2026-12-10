package service

import (
	"github.com/Tencent/WeKnora/internal/types"
	"testing"
)

// Historical search-provider rows are retained, never re-enabled on upgrade.
func TestBankDistributionRejectsLegacyExternalSearch(t *testing.T) {
	for _, kind := range []types.WebSearchProviderType{"bing", "google", "ollama", "duckduckgo", "tavily", "searxng", "serply", "deepseek", "searchapi", "exa", "metaso", "zhipu", "baidu", "bocha", "brave", "keenable"} {
		if validateProviderParameters(kind, types.WebSearchProviderParameters{}) == nil {
			t.Errorf("accepted %s", kind)
		}
	}
}
