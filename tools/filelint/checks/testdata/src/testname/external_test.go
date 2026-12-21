package testname_test

import "testing"

func TestExternal(t *testing.T) {}

func TestWorker(t *testing.T) {} // want `TestWorker must be named after something declared in external.go, but "Worker" is not`
