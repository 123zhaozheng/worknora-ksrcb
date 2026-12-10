package tools

import (
	"context"
	"runtime/debug"

	"github.com/Tencent/WeKnora/internal/logger"
)

// Names of the knowledge tools exposed through the MCP connector.
const (
	ToolListDocuments       = "list_documents"
	ToolQueryKnowledgeGraph = "query_knowledge_graph"
	ToolReadDocument        = "read_document"
	ToolSearchKnowledge     = "search_knowledge"
	ToolWikiReadPage        = "wiki_read_page"
	ToolDataAnalysis        = "data_analysis"
	ToolDataSchema          = "data_schema"
	ToolWikiSearch          = "wiki_search"
)

func RecoverGoroutine(ctx context.Context, label string, onPanic func()) {
	r := recover()
	if r == nil {
		return
	}
	where := "[ToolGoroutine]"
	if label != "" {
		where += " " + label
	}
	logger.Errorf(ctx, "%s panicked: %v\n%s", where, r, debug.Stack())
	if onPanic != nil {
		onPanic()
	}
}
