package tools

import (
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	listDocumentsDefaultPageSize = 20
	listDocumentsMaxPageSize     = 100
)

var listDocumentsTool = BaseTool{
	name: ToolListDocuments,
	description: "List the documents inside one knowledge base, newest first, with pagination and an optional " +
		"title filter.\nUse it to see what a knowledge base contains or to find a document by name; each entry " +
		"carries the doc://N handle that read_document accepts.",
	schema: json.RawMessage(`{
  "type": "object",
  "properties": {
    "knowledge_base_id": {
      "type": "string",
      "description": "kb://N knowledge-base handle from the runtime context",
      "minLength": 1
    },
    "keyword": {
      "type": "string",
      "description": "Optional substring to match against document titles and file names"
    },
    "page": {
      "type": "integer",
      "description": "1-based page number (default 1)",
      "minimum": 1
    },
    "page_size": {
      "type": "integer",
      "description": "Documents per page (default 20, max 100)",
      "minimum": 1,
      "maximum": 100
    }
  },
  "required": ["knowledge_base_id"]
}`),
}

// ListDocumentsInput defines the input parameters for list_documents.
type ListDocumentsInput struct {
	KnowledgeBaseID string `json:"knowledge_base_id"`
	Keyword         string `json:"keyword,omitempty"`
	Page            int    `json:"page,omitempty"`
	PageSize        int    `json:"page_size,omitempty"`
}

// ListDocumentsTool pages through the documents of one knowledge base.
type ListDocumentsTool struct {
	BaseTool
	knowledgeService interfaces.KnowledgeService
	searchTargets    types.SearchTargets
}

// listDocumentsScopeCap bounds how many tagged documents are loaded when a
// turn pins both explicit documents and tags on the same knowledge base, the
// one case where the union has to be paged in memory.
const listDocumentsScopeCap = 1000
