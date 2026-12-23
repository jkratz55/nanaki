package e2e

import (
	"os"
	"testing"

	"github.com/jkratz55/nanaki/test/e2e/stack"
)

func TestMain(m *testing.M) {
	os.Exit(stack.Main(m))
}
