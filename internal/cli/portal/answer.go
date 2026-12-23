package portal

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// PageSize is the largest that the API allows.
const PageSize = 100

// Answer is what the Portal has answered.
type Answer[T any] struct {
	Value T
	// Raw is the same as it was received. It may contain more than this version of the CLI
	// knows about.
	Raw json.RawMessage
}

// Read reads the answer to a request, or returns the reason why there is none.
func Read[T any](response *http.Response, err error) (Answer[T], error) {
	var answer Answer[T]
	if err != nil {
		return answer, fmt.Errorf("call the Portal: %w", err)
	}
	defer func() { _ = response.Body.Close() }()
	if answer.Raw, err = io.ReadAll(response.Body); err != nil {
		return answer, fmt.Errorf("read the answer of the Portal: %w", err)
	}
	if response.StatusCode >= http.StatusMultipleChoices {
		return answer, newError(response, answer.Raw)
	}
	// Whatever else is at the address may answer everything with a page for browsers.
	if !strings.Contains(response.Header.Get("Content-Type"), "json") {
		return answer, &strangeAnswerError{status: response.StatusCode, text: "with something other than JSON"}
	}
	if err := json.Unmarshal(answer.Raw, &answer.Value); err != nil {
		return answer, fmt.Errorf("read the answer of the Portal: %w", err)
	}
	return answer, nil
}

// List is a list, or the beginning of one.
type List[T any] struct {
	Items []T
	Total int // how many there are altogether
	// Raw is the list as if the Portal had returned all items on one page.
	Raw json.RawMessage
}

// ReadList reads one page after the other until it has all items, or as many as limit says.
// A limit of 0 means all.
func ReadList[T any](limit int, fetch func(page, pageSize int) (*http.Response, error)) (List[T], error) {
	type page struct {
		Items []json.RawMessage `json:"items"`
		Total int               `json:"total"`
	}
	var list List[T]
	raw := []json.RawMessage{}
	size := PageSize
	if limit > 0 {
		size = min(size, limit)
	}
	for number := 1; ; number++ {
		answer, err := Read[page](fetch(number, size)) //nolint:bodyclose // Read closes it.
		if err != nil {
			return list, err
		}
		raw = append(raw, answer.Value.Items...)
		list.Total = answer.Value.Total
		if len(answer.Value.Items) == 0 || len(raw) >= list.Total || limit > 0 && len(raw) >= limit {
			break
		}
	}
	if limit > 0 {
		raw = raw[:min(len(raw), limit)]
	}
	list.Items = make([]T, len(raw))
	for i, item := range raw {
		if err := json.Unmarshal(item, &list.Items[i]); err != nil {
			return list, fmt.Errorf("read the answer of the Portal: %w", err)
		}
	}
	var err error
	list.Raw, err = json.Marshal(map[string]any{"items": raw, "page": 1, "pageSize": len(raw), "total": list.Total})
	if err != nil {
		return list, fmt.Errorf("put the pages together: %w", err)
	}
	return list, nil
}
