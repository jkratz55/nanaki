package stream

import (
	"strings"
	"unicode/utf8"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// sendable returns the message, or a repaired copy and the reason if it cannot be encoded,
// because it contains text that is not UTF-8. gRPC would end the stream over such a message.
// The Agent would then try again without end, so that one instance would cut off all others.
// The original stays as it is, because others may be reading it.
func sendable[M proto.Message](message M) (result M, problem error) {
	if _, problem = proto.Marshal(message); problem == nil {
		return message, nil
	}
	result = proto.CloneOf(message)
	repairText(result.ProtoReflect())
	return result, problem
}

// repairText replaces whatever is not UTF-8 in the message and those in it.
func repairText(message protoreflect.Message) {
	message.Range(func(field protoreflect.FieldDescriptor, value protoreflect.Value) bool {
		switch {
		case field.IsList():
			list := value.List()
			for i := range list.Len() {
				list.Set(i, repaired(list.Get(i)))
			}
		case field.IsMap():
			entries := value.Map()
			var keys []protoreflect.MapKey // No key may be added while Range runs.
			entries.Range(func(key protoreflect.MapKey, _ protoreflect.Value) bool {
				keys = append(keys, key)
				return true
			})
			for _, key := range keys {
				value := entries.Get(key)
				entries.Clear(key)
				entries.Set(repaired(key.Value()).MapKey(), repaired(value))
			}
		default:
			message.Set(field, repaired(value))
		}
		return true
	})
}

// repaired returns a value without invalid text.
func repaired(value protoreflect.Value) protoreflect.Value {
	switch content := value.Interface().(type) {
	case protoreflect.Message:
		repairText(content)
	case string:
		return protoreflect.ValueOfString(strings.ToValidUTF8(content, string(utf8.RuneError)))
	}
	return value
}
