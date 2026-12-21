package checks

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestSourceFile_Classification(t *testing.T) {
	tests := []struct {
		name           string
		file           sourceFile
		wantTest       bool
		wantEndToEnd   bool
		wantTestedPath string
	}{
		{
			name:           "test file",
			file:           sourceFile{path: "/src/internal/worker_test.go", name: "worker_test.go"},
			wantTest:       true,
			wantTestedPath: "/src/internal/worker.go",
		},
		{
			name:           "end-to-end suite",
			file:           sourceFile{path: "/src/test/e2e/redis_test.go", name: "redis_test.go"},
			wantTest:       true,
			wantEndToEnd:   true,
			wantTestedPath: "/src/test/e2e/redis.go",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.wantTest, tt.file.isTest())
			assert.Equal(t, tt.wantEndToEnd, tt.file.isEndToEnd())
			assert.Equal(t, tt.wantTestedPath, tt.file.testedPath())
		})
	}

	assert.False(t, sourceFile{name: "worker.go"}.isTest())
}
