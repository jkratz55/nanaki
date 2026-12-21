package fatal

import "go.uber.org/zap"

func f(logger *zap.Logger) {
	logger.Fatal("x") // want forbidigo
	logger.Panic("x") // want forbidigo
}
