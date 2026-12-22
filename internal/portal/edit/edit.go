package edit

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/oapi-codegen/nullable"

	"github.com/jkratz55/nanaki/internal/instancespec"
	"github.com/jkratz55/nanaki/internal/portal/audit"
	"github.com/jkratz55/nanaki/internal/portal/problem"
)

// Scalar are the types of single values.
type Scalar interface {
	~string | ~bool | ~int | ~int32 | ~int64
}

// Edit collects the consequences of applying a request.
type Edit struct {
	isNew    bool
	details  []audit.Detail
	problems []instancespec.FieldError
}

// Create returns an Edit for something new.
func Create() *Edit {
	return &Edit{isNew: true}
}

// Update returns an Edit for something that exists.
func Update() *Edit {
	return &Edit{}
}

// Set applies wanted to target. If wanted is nil, target stays as it is.
func Set[T Scalar](e *Edit, field string, target, wanted *T) {
	if wanted == nil || *wanted == *target {
		return
	}
	note(e, field, *target, *wanted)
	*target = *wanted
}

// SetOnce is Set for a value that cannot change once it exists.
func SetOnce[T Scalar](e *Edit, field string, target, wanted *T) {
	if wanted != nil && *wanted != *target && !e.isNew {
		e.Require(false, field, instancespec.CodeImmutableField, "cannot be changed from %q", fmt.Sprint(*target))
		return
	}
	Set(e, field, target, wanted)
}

// SetOptional is Set for a value that there may not be. A null in wanted removes it.
func SetOptional[T Scalar](e *Edit, field string, target **T, wanted nullable.Nullable[T]) {
	if !wanted.IsSpecified() {
		return
	}
	var value *T
	if !wanted.IsNull() {
		value = new(wanted.MustGet())
	}
	if before, after := text(*target), text(value); before != after || (*target == nil) != (value == nil) {
		note(e, field, before, after)
		*target = value
	}
}

// text describes an optional value for the audit log.
func text[T Scalar](value *T) string {
	if value == nil {
		return ""
	}
	return fmt.Sprint(*value)
}

// SetList is Set for a list.
func SetList(e *Edit, field string, target, wanted *[]string) {
	if wanted == nil || slices.Equal(*target, *wanted) {
		return
	}
	note(e, field, *target, *wanted)
	*target = *wanted
}

func note[T Scalar | []string](e *Edit, field string, before, after T) {
	if e.isNew {
		e.Note(audit.Value(field, after))
		return
	}
	e.Note(audit.Change(field, before, after))
}

// IsNew reports whether something is being created.
func (e *Edit) IsNew() bool {
	return e.isNew
}

// Note adds details that Set does not find out by itself.
func (e *Edit) Note(details ...audit.Detail) {
	e.details = append(e.details, details...)
}

// Require adds a problem unless ok is true. The message continues the field's name.
func (e *Edit) Require(ok bool, field string, code instancespec.Code, format string, args ...any) {
	if !ok {
		e.Reject(instancespec.FieldError{Field: field, Code: code, Message: fmt.Sprintf(format, args...)})
	}
}

// Reject adds problems.
func (e *Edit) Reject(problems ...instancespec.FieldError) {
	e.problems = append(e.problems, problems...)
}

// RequireLine checks a text that must not be empty and is shown on one line, such as a
// name.
func (e *Edit) RequireLine(field, value string, maxLength int) {
	e.Require(strings.TrimSpace(value) != "", field, problem.FieldRequired, "must not be empty")
	e.Require(!strings.ContainsFunc(value, unicode.IsControl), field, problem.FieldInvalid, "must be a single line")
	e.LimitText(field, value, maxLength)
}

// LimitText checks the length of a text.
func (e *Edit) LimitText(field, value string, maxLength int) {
	e.Require(utf8.RuneCountInString(value) <= maxLength, field, problem.FieldTooLong,
		"must be at most %d characters long", maxLength)
	// PostgreSQL would refuse such a text, which would look like an internal error.
	e.Require(utf8.ValidString(value) && !strings.Contains(value, "\x00"), field, problem.FieldInvalid, "must be valid text")
}

// Err returns the problems as a *problem.Error, or nil if there are none.
func (e *Edit) Err() error {
	if len(e.problems) == 0 {
		return nil
	}
	return problem.Invalid(e.problems...)
}

// HasChanges reports whether there is anything to write.
func (e *Edit) HasChanges() bool {
	return e.isNew || len(e.details) > 0
}

// Details returns what has changed, for the audit log.
func (e *Edit) Details() []audit.Detail {
	return e.details
}

// Found turns the database's "no rows" into the problem that what does not exist.
func Found[T any](row T, err error, what string) (T, error) {
	if errors.Is(err, pgx.ErrNoRows) {
		return row, problem.NotFound(what)
	}
	return row, err
}
