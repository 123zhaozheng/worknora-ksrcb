package tools

import (
	"encoding/json"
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
