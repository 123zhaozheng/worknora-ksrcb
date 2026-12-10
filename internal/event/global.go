package event

import (
	"context"
	"sync"
)

var (
	// globalEventBus is the global event bus instance
	globalEventBus *EventBus
	once           sync.Once
)

// GetGlobalEventBus returns the global event bus instance
// It uses singleton pattern to ensure only one instance exists
func GetGlobalEventBus() *EventBus {
	once.Do(func() {
		globalEventBus = NewEventBus()
	})
	return globalEventBus
}

// On registers an event handler on the global event bus
func On(eventType EventType, handler EventHandler) {
	GetGlobalEventBus().On(eventType, handler)
}

// Emit publishes an event to the global event bus
func Emit(ctx context.Context, event Event) error {
	return GetGlobalEventBus().Emit(ctx, event)
}

// EmitAndWait publishes an event to the global event bus and waits for all handlers
func EmitAndWait(ctx context.Context, event Event) error {
	return GetGlobalEventBus().EmitAndWait(ctx, event)
}
