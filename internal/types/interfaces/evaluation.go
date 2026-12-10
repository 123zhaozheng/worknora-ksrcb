package interfaces

import (
	"github.com/Tencent/WeKnora/internal/types"
)

// Metrics defines interface for computing evaluation metrics
type Metrics interface {
	// Compute calculates metric score based on input data
	Compute(metricInput *types.MetricInput) float64
}
