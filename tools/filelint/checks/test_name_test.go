package checks

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"golang.org/x/tools/go/analysis/analysistest"
)

func TestTestName(t *testing.T) {
	analysistest.Run(t, analysistest.TestData(), TestName, "testname", "testname/test/e2e")
}

func TestTestSubject(t *testing.T) {
	tests := []struct {
		function string
		subject  string
		isTest   bool
	}{
		{function: "TestWorker_RetriesOnConflict", subject: "Worker", isTest: true},
		{function: "TestWorker", subject: "Worker", isTest: true},
		{function: "Test_worker", subject: "", isTest: true},
		{function: "TestMain"},
		{function: "Testify"},
		{function: "newWorker"},
	}
	for _, tt := range tests {
		t.Run(tt.function, func(t *testing.T) {
			subject, isTest := testSubject(tt.function)
			assert.Equal(t, tt.subject, subject)
			assert.Equal(t, tt.isTest, isTest)
		})
	}
}

func TestLowerFirst(t *testing.T) {
	assert.Equal(t, "parseLine", lowerFirst("ParseLine"))
	assert.Equal(t, "parseLine", lowerFirst("parseLine"))
	assert.Empty(t, lowerFirst(""))
}
