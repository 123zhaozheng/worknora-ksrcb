package types

import (
	"context"
	"database/sql/driver"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"
)

// Write modes for MemoryConfig.
const (
	// MemoryWriteExplicitOnly records only what the user explicitly asked to
	// remember. No background LLM call is made.
	MemoryWriteExplicitOnly = "explicit_only"
	// MemoryWriteAuto additionally distills memories from the conversation in
	// a background task.
	MemoryWriteAuto = "auto"
)

// DefaultMemoryMaxItems 分别限制每个主体的活跃条目和待确认条目数量。
// 活跃条目超限时归档低排名项；待确认条目超限时归档最旧项。
const DefaultMemoryMaxItems = 200

// MemoryDisabledContextKey marks a request whose agent opted out of memory.
// The agent switch is per-request rather than per-scope, so it travels in the
// context instead of the database: the same user talking to two agents gets
// memory in one conversation and not the other.
//
// Exported because logger.CloneContext rebuilds contexts from an allowlist of
// keys, and the memory write path (extraction, explicit remember, document
// affinity) runs on the far side of one of those rebuilds. A key left
// unexported here would be silently dropped there, leaving an opted-out agent
// unable to read memory while still writing to it.
const MemoryDisabledContextKey ContextKey = "MemoryDisabled"

// WithMemoryDisabled marks the current request as not allowed to read memory.
func WithMemoryDisabled(ctx context.Context) context.Context {
	return context.WithValue(ctx, MemoryDisabledContextKey, true)
}

// MemoryAllowedForAgent reports whether the agent handling this request
// permits memory. Absence of the marker means allowed, so every existing call
// site keeps working and only an explicit opt-out turns memory off.
func MemoryAllowedForAgent(ctx context.Context) bool {
	if ctx == nil {
		return true
	}
	disabled, ok := ctx.Value(MemoryDisabledContextKey).(bool)
	return !(ok && disabled)
}

// MemoryConfig is the workspace-level memory switch, stored as JSONB on
// tenants. It is deliberately small: everything a workspace admin can decide
// fits in four fields.
type MemoryConfig struct {
	// Enabled defaults to false. Memory retains user statements across
	// sessions, so a workspace admin has to turn it on deliberately.
	Enabled bool `json:"enabled"`
	// WriteMode is MemoryWriteExplicitOnly or MemoryWriteAuto.
	WriteMode string `json:"write_mode"`
	// ExtractModelID is the model used by the background extraction task.
	// Empty means "use the model the conversation itself used", which is what
	// the settings UI promises, so the extraction task must never fail merely
	// because this is blank.
	ExtractModelID string `json:"extract_model_id"`
	// MaxItems 分别限制每个主体的 active 和 pending 条数；0 使用默认值。
	MaxItems int `json:"max_items"`
	// ExtractDelaySeconds is how long a finished turn waits before
	// distillation runs. Waiting lets one model call cover the several
	// messages a user usually sends in a row. 0 means the default.
	ExtractDelaySeconds int `json:"extract_delay_seconds"`
	// ExtractMinIntervalSeconds is the floor between two distillation runs for
	// the same person, and exists purely to bound cost. It never drops a turn:
	// a turn arriving inside the interval is queued and picked up by the next
	// run. 0 means the default.
	ExtractMinIntervalSeconds int `json:"extract_min_interval_seconds"`
	// ExtractInstructions are workspace-specific rules appended to the
	// distillation prompt, for policies the product cannot guess ("never record
	// customer names", "always note the environment a question is about").
	ExtractInstructions string `json:"extract_instructions"`
	// InterestThreshold is how many separate conversations must touch a topic
	// before it becomes a stored interest. 0 means the default. Setting it to 1
	// records every topic on first sight, which is usually too noisy.
	InterestThreshold int `json:"interest_threshold"`
	// EmbeddingModelID is the single model used to score memory against a
	// question. It is pinned per workspace: knowledge bases each have their
	// own embedding model, and grabbing whichever one happens to be listed
	// first would mix incomparable vector spaces. Blank means semantic recall
	// is off and matching stays lexical.
	EmbeddingModelID string `json:"embedding_model_id"`
	// VectorRecall adds semantic similarity to memory recall. Nil means on
	// when an embedding model is reachable.
	//
	// Lexical matching alone cannot find a memory the user has re-worded, which
	// is most of them: "回答直接给结论" and "别铺垫那么多" share no tokens. The
	// cost is one embedding call per turn, bounded and degraded to lexical on
	// failure, so the feature never becomes a reason a chat is slow.
	VectorRecall *bool `json:"vector_recall"`
	// RetrievalConditioning lets memory shape retrieval — query rewriting and
	// per-document ranking — rather than only being appended to the answer
	// prompt. This is where memory earns its keep in a knowledge-base product.
	RetrievalConditioning *bool `json:"retrieval_conditioning"`
}

// Interest promotion bounds.
const (
	DefaultMemoryInterestThreshold = 3
	MaxMemoryInterestThreshold     = 20
	// MemoryDocAffinityMinHits is how many times a document must appear in
	// answers before it counts as a habit: one citation is noise, two is a
	// pattern. The rewriter, the reranker, the memory manager list and the
	// Wiki highlight all use this same floor.

)

// VectorRecallEnabled reports whether recall may use semantic similarity.
func (c *MemoryConfig) VectorRecallEnabled() bool {
	if c == nil || !c.Enabled {
		return false
	}
	return c.VectorRecall == nil || *c.VectorRecall
}

// RetrievalConditioningEnabled reports whether memory may shape retrieval.
// Nil means on: a memory feature that cannot improve retrieval is most of the
// value left on the table in a knowledge-base product.
func (c *MemoryConfig) RetrievalConditioningEnabled() bool {
	if c == nil || !c.Enabled {
		return false
	}
	return c.RetrievalConditioning == nil || *c.RetrievalConditioning
}

// EffectiveInterestThreshold returns the promotion threshold for a nil config.
func (c *MemoryConfig) EffectiveInterestThreshold() int {
	if c == nil || c.InterestThreshold <= 0 {
		return DefaultMemoryInterestThreshold
	}
	if c.InterestThreshold > MaxMemoryInterestThreshold {
		return MaxMemoryInterestThreshold
	}
	return c.InterestThreshold
}

// MaxMemoryExtractInstructionsRunes bounds the custom prompt so one workspace
// cannot turn every distillation call into a large prompt.
const MaxMemoryExtractInstructionsRunes = 1000

func (c MemoryConfig) Value() (driver.Value, error) { return json.Marshal(c) }

func (c *MemoryConfig) Scan(value interface{}) error {
	if value == nil {
		return nil
	}
	var b []byte
	switch v := value.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		return nil
	}
	if len(b) == 0 {
		return nil
	}
	return json.Unmarshal(b, c)
}

// Normalize applies defaults and rejects unknown write modes.
func (c *MemoryConfig) Normalize() {
	if c == nil {
		return
	}
	if c.WriteMode != MemoryWriteAuto {
		c.WriteMode = MemoryWriteExplicitOnly
	}
	c.ExtractModelID = strings.TrimSpace(c.ExtractModelID)
	c.EmbeddingModelID = strings.TrimSpace(c.EmbeddingModelID)
	if c.MaxItems <= 0 {
		c.MaxItems = DefaultMemoryMaxItems
	}
	if c.MaxItems > 2000 {
		c.MaxItems = 2000
	}
	c.ExtractDelaySeconds = clampSeconds(
		c.ExtractDelaySeconds, DefaultMemoryExtractDelaySeconds,
		MinMemoryExtractDelaySeconds, MaxMemoryExtractDelaySeconds,
	)
	c.ExtractMinIntervalSeconds = clampSeconds(
		c.ExtractMinIntervalSeconds, DefaultMemoryExtractMinIntervalSeconds,
		0, MaxMemoryExtractMinIntervalSeconds,
	)
	if c.InterestThreshold <= 0 {
		c.InterestThreshold = DefaultMemoryInterestThreshold
	}
	if c.InterestThreshold > MaxMemoryInterestThreshold {
		c.InterestThreshold = MaxMemoryInterestThreshold
	}
	c.ExtractInstructions = strings.TrimSpace(c.ExtractInstructions)
	if runes := []rune(c.ExtractInstructions); len(runes) > MaxMemoryExtractInstructionsRunes {
		c.ExtractInstructions = strings.TrimSpace(string(runes[:MaxMemoryExtractInstructionsRunes]))
	}
}

// Bounds for the distillation timers. The lower bound on the delay is not a
// safety rail but a cost one: a delay near zero turns a burst of messages into
// one model call per message.
const (
	DefaultMemoryExtractDelaySeconds       = 90
	MinMemoryExtractDelaySeconds           = 5
	MaxMemoryExtractDelaySeconds           = 3600
	DefaultMemoryExtractMinIntervalSeconds = 300
	MaxMemoryExtractMinIntervalSeconds     = 86400
)

func clampSeconds(value, fallback, minimum, maximum int) int {
	if value <= 0 {
		value = fallback
	}
	if value < minimum {
		value = minimum
	}
	if value > maximum {
		value = maximum
	}
	return value
}

// ExtractDelay is the debounce window for a possibly nil config.
func (c *MemoryConfig) ExtractDelay() time.Duration {
	if c == nil || c.ExtractDelaySeconds <= 0 {
		return time.Duration(DefaultMemoryExtractDelaySeconds) * time.Second
	}
	return time.Duration(c.ExtractDelaySeconds) * time.Second
}

// ExtractMinInterval is the floor between two runs for a possibly nil config.
func (c *MemoryConfig) ExtractMinInterval() time.Duration {
	if c == nil || c.ExtractMinIntervalSeconds <= 0 {
		return time.Duration(DefaultMemoryExtractMinIntervalSeconds) * time.Second
	}
	return time.Duration(c.ExtractMinIntervalSeconds) * time.Second
}

// EffectiveMaxItems 返回每个主体各自的 active/pending 上限，兼容 nil 配置。
func (c *MemoryConfig) EffectiveMaxItems() int {
	if c == nil || c.MaxItems <= 0 {
		return DefaultMemoryMaxItems
	}
	return c.MaxItems
}

// AutoExtractEnabled reports whether the background distillation task should
// run. A nil or disabled config never extracts.
func (c *MemoryConfig) AutoExtractEnabled() bool {
	return c != nil && c.Enabled && c.WriteMode == MemoryWriteAuto
}

// MemoryEnabled reports whether the workspace switch is on.
func (c *MemoryConfig) MemoryEnabled() bool {
	return c != nil && c.Enabled
}

// Patterns for material that must never become a long-term note. A memory is
// injected into the system prompt of every later turn, so a credential that
// lands here is not just retained, it is re-sent to a model repeatedly.
//
// The list is deliberately specific rather than clever. The previous attempt at
// this feature matched loosely and mangled ordinary long order numbers while
// still leaving the tail of an ID card in place, which is the worst of both
// outcomes: the user loses correct memories and keeps the sensitive one.
var sensitivePatterns = []*regexp.Regexp{
	// Provider tokens, matched by their documented prefixes.
	regexp.MustCompile(`\bsk-[A-Za-z0-9_\-]{16,}`),
	regexp.MustCompile(`\bsk_(live|test)_[A-Za-z0-9]{16,}`),
	regexp.MustCompile(`\b(ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}`),
	regexp.MustCompile(`\bxox[baprs]-[A-Za-z0-9\-]{10,}`),
	regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}`),
	regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`),
	// A value assigned to something that names itself a secret.
	// The value stops at whitespace or CJK punctuation: Chinese has no spaces,
	// so a greedy \S+ would swallow the rest of the sentence and redact a whole
	// legitimate memory along with the secret.
	regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token|api[_\- ]?key|access[_\- ]?key)\b` +
		`\s*[:=＝：]\s*[^\s，。、；：！？,;]+`),
	// No \b here: Go's word boundary is ASCII-only, so it never matches before
	// a CJK character and would silently disable this rule.
	regexp.MustCompile(`(密码|口令|密钥|秘钥)\s*[:=＝：是为]?\s*[^\s，。、；：！？,;]+`),
	// Mainland China resident ID: anchored on a plausible birth date so long
	// order numbers and other 18-digit strings are not caught.
	regexp.MustCompile(`\b[1-9]\d{5}(19|20)\d{2}(0[1-9]|1[0-2])(0[1-9]|[12]\d|3[01])\d{3}[\dXx]\b`),
	// Bank card numbers, optionally spaced or dashed into groups.
	regexp.MustCompile(`\b\d{4}[ \-]?\d{4}[ \-]?\d{4}[ \-]?\d{2,7}\b`),
	// Mainland China mobile numbers.
	regexp.MustCompile(`\b1[3-9]\d{9}\b`),
	// Long opaque high-entropy strings: what an unrecognised token looks like.
	regexp.MustCompile(`\b[A-Za-z0-9_\-]{40,}\b`),
}

// UsedMemory is the per-turn record of which memories were injected. It is
// returned to the client so the chat UI can show, and let the user delete,
// exactly what influenced an answer.
type UsedMemory struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Content string `json:"content"`
}

// UsedMemories is the persisted per-message list.
type UsedMemories []UsedMemory

func (u UsedMemories) Value() (driver.Value, error) {
	if u == nil {
		return json.Marshal([]UsedMemory{})
	}
	return json.Marshal(u)
}

func (u *UsedMemories) Scan(value interface{}) error {
	if value == nil {
		*u = make(UsedMemories, 0)
		return nil
	}
	var b []byte
	switch v := value.(type) {
	case []byte:
		b = v
	case string:
		b = []byte(v)
	default:
		*u = make(UsedMemories, 0)
		return nil
	}
	if len(b) == 0 {
		*u = make(UsedMemories, 0)
		return nil
	}
	return json.Unmarshal(b, u)
}

// CosineSimilarity scores two vectors in [-1, 1]. Mismatched lengths score 0:
// vectors from different models are not comparable, and guessing is worse than
// declining to answer.
func CosineSimilarity(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, normA, normB float64
	for i := range a {
		x, y := float64(a[i]), float64(b[i])
		dot += x * y
		normA += x * x
		normB += y * y
	}
	if normA == 0 || normB == 0 {
		return 0
	}
	return dot / (math.Sqrt(normA) * math.Sqrt(normB))
}
