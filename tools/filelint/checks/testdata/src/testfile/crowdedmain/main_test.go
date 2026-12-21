package crowdedmain // want `main_test.go may contain only TestMain, because there is no main.go beside it`

import (
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(m.Run()) }

func newFixture() {}
