package tools

import (
	"errors"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

type graphConfigSummary struct {
	Nodes     []string
	Relations []string
}

var errGraphQueryPanicked = errors.New("knowledge graph query failed with an internal error")

var queryKnowledgeGraphTool = BaseTool{
	name: ToolQueryKnowledgeGraph,
	description: "Query the knowledge graph of graph-enabled knowledge bases to explore how entities relate " +
		"(for example \"relationship between Docker and Kubernetes\"). Put the entity names in query. Returns " +
		"the matching entities' relations and the chunks they were extracted from, then chunks found by text " +
		"search, with chunk://N handles.\nUse search_knowledge for ordinary text retrieval and " +
		"read_document(id=chunk://N, context=k) to read around a chunk.",
	schema: utils.GenerateSchema[QueryKnowledgeGraphInput](),
}

// QueryKnowledgeGraphInput defines the input parameters for query knowledge graph tool
type QueryKnowledgeGraphInput struct {
	KnowledgeBaseIDs []string `json:"knowledge_base_ids" jsonschema:"Array of kb://N knowledge base handles to query"`
	Query            string   `json:"query" jsonschema:"Query content (entity name or query text)"`
}

// QueryKnowledgeGraphTool queries the knowledge graph for entities and relationships
type QueryKnowledgeGraphTool struct {
	BaseTool
	knowledgeService      interfaces.KnowledgeBaseService
	scopeKnowledgeService interfaces.KnowledgeService
	searchTargets         types.SearchTargets
	scopeEnforced         bool
	graphRepo             interfaces.RetrieveGraphRepository
	chunkRepo             interfaces.ChunkRepository
}

const (
	// graphQueryMaxTerms bounds the entity-name terms sent to the graph store.
	graphQueryMaxTerms = 8
	// graphQueryMaxChunks bounds the evidence chunks displayed per knowledge base.
	graphQueryMaxChunks = 10
	// graphQueryChunkBatchSize bounds each evidence lookup, independently of the output cap.
	graphQueryChunkBatchSize = 128
	// graphQueryMaxEvidenceCandidates bounds validation work per knowledge base,
	// including candidates that are missing, disabled or outside the query scope.
	graphQueryMaxEvidenceCandidates = 512
	// graphQueryMaxRelations bounds the relations returned to the model.
	graphQueryMaxRelations = 30
)

// graphTruncation records what the caps above left out, per source. The zero
// value means nothing was dropped. A capped result must say so: a relation
// list read without a marker is the entity's whole neighbourhood to the model,
// and it then answers "X is not related to Y" from a list that never held Y.
type graphTruncation struct {
	relationsShown           int
	relationsTotal           int
	chunksShown              int
	chunksTotal              int
	termsMatched             int
	termsTotal               int
	validationLimited        bool
	candidatesValidatedTotal int
}

// graphLookup contains a validated graph and the evidence selected for display.
// The counts describe valid in-scope evidence before and after the display cap.
// They are lower bounds when the candidate validation limit stopped the scan.
type graphLookup struct {
	graph               *types.GraphData
	chunks              []*types.SearchResult
	chunksShown         int
	chunksTotal         int
	validationLimited   bool
	candidatesValidated int
}
