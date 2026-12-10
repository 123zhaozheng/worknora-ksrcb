package tools

// wikiSourceDocument is a source document named by a model-supplied
// source_refs entry, resolved once against server data. Every Wiki mutation
// tool derives both the stored "uuid|title" refs and any KB routing hints from
// this single resolution, so the model-supplied title suffix is never trusted
// and each document is looked up exactly once.
type wikiSourceDocument struct {
	ID              string
	Title           string
	KnowledgeBaseID string
}
