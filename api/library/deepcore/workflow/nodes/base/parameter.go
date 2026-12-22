package base

import (
	"encoding/json"
	"math"
	"strings"

	"github.com/allotroper/floqex/api/library/deepcore/workflow/nodes/constant"
)

// TypedParameter checks the JSON shape without coercing strings, truthiness
// or null. Integers must survive a round trip through a browser and a checkpoint.
func TypedParameter(t constant.ParameterType, value any) (any, bool) {
	switch t {
	case constant.ParameterTypeString:
		v, ok := value.(string)
		return v, ok && !strings.ContainsRune(v, 0)
	case constant.ParameterTypeInt:
		var v int64
		switch n := value.(type) {
		case json.Number:
			i, err := n.Int64()
			if err != nil {
				return nil, false
			}
			v = i
		case int:
			v = int64(n)
		case int64:
			v = n
		case float64:
			if math.Trunc(n) != n {
				return nil, false
			}
			v = int64(n)
		default:
			return nil, false
		}
		return v, v > -(1<<53) && v < 1<<53
	case constant.ParameterTypeFloat:
		switch n := value.(type) {
		case json.Number:
			v, err := n.Float64()
			return v, err == nil
		case float64:
			return n, !math.IsInf(n, 0) && !math.IsNaN(n)
		case int64:
			return float64(n), true
		case int:
			return float64(n), true
		}
	case constant.ParameterTypeBool:
		v, ok := value.(bool)
		return v, ok
	case constant.ParameterTypeArray:
		switch v := value.(type) {
		case []any:
			return v, v != nil
		case []string:
			if v == nil {
				return nil, false
			}
			out := make([]any, len(v))
			for i, s := range v {
				out[i] = s
			}
			return out, true
		}
	case constant.ParameterTypeObject:
		v, ok := value.(map[string]any)
		return v, ok && v != nil
	}
	return nil, false
}
