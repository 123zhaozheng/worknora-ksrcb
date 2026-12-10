package event

import (
	"context"
	"fmt"
	"maps"
	"sync"

	"github.com/google/uuid"

	"github.com/Tencent/WeKnora/internal/logger"
)

// EventType represents the type of event in the system
type EventType string

const (
	// Query processing events
	EventQueryReceived EventType = "query.received" // 用户查询到达
	// 查询验证完成
	// 查询预处理
	EventQueryRewrite EventType = "query.rewrite" // 查询改写
	// 查询改写完成

	// Retrieval events
	EventRetrievalStart EventType = "retrieval.start" // 检索开始
	// 向量检索
	// 关键词检索
	// 实体检索
	// 检索完成

	// Rerank events
	EventRerankStart EventType = "rerank.start" // 排序开始
	// 排序完成

	// Merge events
	// 合并开始
	// 合并完成

	// Chat completion events
	// 聊天生成开始
	// 聊天生成完成
	// 聊天流式输出

	// Agent events
	// Agent 查询开始
	// Agent 计划生成
	// Agent 步骤执行
	// Agent 工具调用
	// Agent 完成

	// Agent streaming events (for real-time feedback)
	// User-facing intermediate update
	// Agent 思考过程
	// bounded command output
	// 工具调用通知
	// 工具结果
	// Agent 反思
	// 知识引用
	// 最终答案

	// MCP tool human approval (issue #1173)

	// EventAgentPromptRequired requests user input (ask_user). The request and answer travel as the
	// prompt kind's JSON, so a new kind needs no new event.

	// MCP OAuth in-conversation authorization prompt: emitted when an
	// OAuth-enabled MCP service is invoked but the current user has not
	// authorized it yet. The agent pauses until the user authorizes (or the
	// wait times out / is canceled).

	// Error events
	// 错误事件

	// Long-term memory recalled for this turn. Emitted once, before the answer
	// streams, so the UI can show which memories the answer saw.

	// EventContextCompacted is emitted when older conversation was summarized
	// away to fit the context window.

	// EventUserMessageInjected is emitted when a message the user appended
	// while the run was in flight was accepted into the running turn (see
	// agent drainSteerMessages).

	// Session events
	// 会话标题更新

	// Control events
	// 停止对话生成
)

// Event represents an event in the system
type Event struct {
	ID        string                 // 事件ID (自动生成UUID，用于流式更新追踪)
	Type      EventType              // 事件类型
	SessionID string                 // 会话ID
	Data      interface{}            // 事件数据
	Metadata  map[string]interface{} // 事件元数据
	RequestID string                 // 请求ID
}

// EventHandler is a function that handles events
type EventHandler func(ctx context.Context, event Event) error

// snapshotEventForHandler returns a per-handler copy of the event with an
// isolated metadata map, for delivery paths that run handlers concurrently
// against one Event value.
func snapshotEventForHandler(event Event) Event {
	e := event
	e.Metadata = maps.Clone(e.Metadata)
	return e
}

// EventBus manages event publishing and subscription
type EventBus struct {
	mu        sync.RWMutex
	handlers  map[EventType][]EventHandler
	asyncMode bool // 是否异步处理事件
}

// NewEventBus creates a new EventBus instance
func NewEventBus() *EventBus {
	return &EventBus{
		handlers:  make(map[EventType][]EventHandler),
		asyncMode: false,
	}
}

// NewAsyncEventBus creates a new EventBus with async mode enabled
func NewAsyncEventBus() *EventBus {
	return &EventBus{
		handlers:  make(map[EventType][]EventHandler),
		asyncMode: true,
	}
}

// On registers an event handler for a specific event type
// Multiple handlers can be registered for the same event type
func (eb *EventBus) On(eventType EventType, handler EventHandler) {
	eb.mu.Lock()
	defer eb.mu.Unlock()

	eb.handlers[eventType] = append(eb.handlers[eventType], handler)
}

// Emit publishes an event to all registered handlers
// Returns error if any handler fails (in sync mode)
// Automatically generates an ID for the event if not provided (from source)
func (eb *EventBus) Emit(ctx context.Context, event Event) error {
	// Auto-generate ID if not provided (from source)
	if event.ID == "" {
		event.ID = uuid.New().String()
	}

	eb.mu.RLock()
	handlers, exists := eb.handlers[event.Type]
	eb.mu.RUnlock()

	if !exists || len(handlers) == 0 {
		// No handlers registered for this event type
		return nil
	}

	if eb.asyncMode {
		// Async mode: fire and forget. Each handler gets its own copy of the
		// event: handlers may annotate what they receive (the WithTiming
		// middleware writes Metadata["duration_ms"]), and a shared metadata
		// map written from concurrent goroutines is a fatal concurrent-map
		// panic the per-handler recover() cannot catch.
		for _, handler := range handlers {
			h := handler // capture loop variable
			e := snapshotEventForHandler(event)
			go func() {
				defer func() {
					if r := recover(); r != nil {
						logger.Errorf(ctx, "event handler panic recovered (type=%s): %v", event.Type, r)
					}
				}()
				_ = h(ctx, e)
			}()
		}
		return nil
	}

	// Sync mode: execute handlers sequentially
	for _, handler := range handlers {
		if err := handler(ctx, event); err != nil {
			return fmt.Errorf("event handler failed for %s: %w", event.Type, err)
		}
	}

	return nil
}

// EmitAndWait publishes an event and waits for all handlers to complete
// This method works in both sync and async mode
// Automatically generates an ID for the event if not provided (from source)
func (eb *EventBus) EmitAndWait(ctx context.Context, event Event) error {
	// Auto-generate ID if not provided (from source)
	if event.ID == "" {
		event.ID = uuid.New().String()
	}

	eb.mu.RLock()
	handlers, exists := eb.handlers[event.Type]
	eb.mu.RUnlock()

	if !exists || len(handlers) == 0 {
		return nil
	}

	var wg sync.WaitGroup
	errChan := make(chan error, len(handlers))

	for _, handler := range handlers {
		wg.Add(1)
		h := handler // capture loop variable
		e := snapshotEventForHandler(event)

		go func() {
			defer wg.Done()
			defer func() {
				if r := recover(); r != nil {
					errChan <- fmt.Errorf("event handler panic (type=%s): %v", event.Type, r)
				}
			}()
			if err := h(ctx, e); err != nil {
				errChan <- err
			}
		}()
	}

	wg.Wait()
	close(errChan)

	// Collect errors
	for err := range errChan {
		if err != nil {
			return fmt.Errorf("event handler failed for %s: %w", event.Type, err)
		}
	}

	return nil
}
