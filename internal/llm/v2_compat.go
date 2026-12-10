package llm

import (
	"reflect"

	"agent-core/internal/llm/v2/middleware"
	"agent-core/internal/llm/v2/types"
)

func requestMemoryContext(request any) (middleware.ContextData, bool) {
	if compatible, ok := request.(interface{ GetV2Context() *types.V2Context }); ok {
		if context := compatible.GetV2Context(); context != nil {
			return middleware.ContextData(*context), true
		}
	}
	value := reflect.Indirect(reflect.ValueOf(request))
	if value.Kind() == reflect.Struct {
		field := value.FieldByName("Context")
		if field.IsValid() && field.CanInterface() && !field.IsZero() {
			switch context := field.Interface().(type) {
			case types.V2Context:
				return middleware.ContextData(context), true
			case *types.V2Context:
				return middleware.ContextData(*context), true
			}
		}
	}
	return middleware.ContextData{}, false
}
