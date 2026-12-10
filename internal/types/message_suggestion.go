package types

// SuggestionAttribution is carried by the next user message after a click, so
// analytics can distinguish a click from a question that was actually sent.
type SuggestionAttribution struct {
	SuggestionSetID string `json:"suggestion_set_id"`
	QuestionID      string `json:"question_id"`
}
