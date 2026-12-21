package sugar

import "go.uber.org/zap"

type worker struct{ logger *zap.Logger }

func (w worker) f() {
	w.logger.Sugar() // want forbidigo
}
