package globals

import "go.uber.org/zap"

func f() {
	zap.L().Info("x")                // want forbidigo
	zap.S()                          // want forbidigo
	zap.ReplaceGlobals(zap.NewNop()) // want forbidigo
}
