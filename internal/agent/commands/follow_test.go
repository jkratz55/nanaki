package commands

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"

	"github.com/jkratz55/nanaki/internal/agentpb"
)

func TestFollow(t *testing.T) {
	type sight struct {
		progress string
		isDone   bool
		err      error
	}
	broken, gone := errors.New("the API server is away"), newFailure(agentpb.CommandResult_ERROR_CODE_NOT_FOUND, "gone")
	for name, test := range map[string]struct {
		sights   []sight // one after the other; the last one stays
		reported []string
		want     error
		took     time.Duration
	}{
		"done at once":         {[]sight{{"b", true, nil}}, []string{"b"}, nil, 0},
		"changes only":         {[]sight{{"a", false, nil}, {"a", false, nil}, {"b", true, nil}}, []string{"a", "b"}, nil, 2 * time.Second},
		"errors pass":          {[]sight{{"a", false, nil}, {"", true, broken}, {"b", true, nil}}, []string{"a", "b"}, nil, 2 * time.Second},
		"failures do not":      {[]sight{{"b", false, nil}, {"", false, gone}}, []string{"b"}, gone, time.Second},
		"never done":           {[]sight{{"b", false, nil}}, []string{"b"}, errTimeUp, 10 * time.Second},
		"done, but not at all": {[]sight{{"b", false, nil}, {"x", true, broken}}, []string{"b"}, errTimeUp, 10 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				began, looks := time.Now(), 0
				var reported []string
				last, err := follow(ctx, work{logger: zap.NewNop(), report: func(progress string) { reported = append(reported, progress) }},
					time.Second, func(context.Context) (string, bool, error) {
						seen := test.sights[min(looks, len(test.sights)-1)]
						looks++
						return seen.progress, seen.isDone, seen.err
					})
				if test.want == nil {
					assert.NoError(t, err)
				} else {
					assert.ErrorIs(t, err, test.want)
				}
				assert.Equal(t, "b", last)
				assert.Equal(t, test.reported, reported)
				assert.Equal(t, test.took, time.Since(began))
			})
		})
	}
}
