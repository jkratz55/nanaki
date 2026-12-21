package clean

import (
	"fmt"

	"go.uber.org/zap"
)

func f(logger *zap.Logger) string {
	logger.Named("clean").Info("allowed", zap.Int("n", 1))
	return fmt.Sprintf("%d", 1)
}
