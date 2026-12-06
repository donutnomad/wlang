// Package types implements wflang's type system (LANGUAGE.md §2.1, §4).
package types

import (
	"fmt"
	"math/big"
	"reflect"
	"strconv"
	"strings"

	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
)

// Built-in language type names.
const (
	// TInt、TUint 是 wflang/v2 的独立 int、uint 类型（Go 的 int、uint），载体是 Go 的 int、uint。
	// 位宽固定为 64 位：这是对 amd64、arm64 的约定，32 位平台的 runtime 拒绝执行 v2 程序。
	// wflang/v1 没有这两个类型，字面量 "int"、"uint" 在 v1 报错（NewLiteral）。
	TInt  = "int"
	TUint = "uint"

	TUint8      = "uint8"
	TUint16     = "uint16"
	TUint32     = "uint32"
	TUint64     = "uint64"
	TInt8       = "int8"
	TInt16      = "int16"
	TInt32      = "int32"
	TInt64      = "int64"
	TFloat32    = "float32"
	TFloat64    = "float64"
	TBoolean    = "boolean"
	TString     = "string"
	TNull       = "null"
	TError      = "error"
	TBigInt     = "bigInt"
	TBigDecimal = "bigDecimal"
	TAny        = "any"
	TOut        = "__out__"
)

// Value is the runtime wrapper for every language value.
// It carries a language type name and a Go carrier value.
type Value struct {
	typ string
	val any
}

// OutArg is the runtime carrier for {"out":"name"} call arguments. The
// registry prepares the actual Go pointer from Current, then calls Commit with
// the updated value after the host function returns.
type OutArg struct {
	Name     string
	TypeName string
	Current  Value
	Commit   func(Value) error
}

// TypeName returns the language type name.
func (v Value) TypeName() string { return v.typ }

// Go returns the carrier Go value.
func (v Value) Go() any { return v.val }

// IsNull reports whether this value is the null typed value.
func (v Value) IsNull() bool { return v.typ == TNull }

// IsError reports whether this value carries an error typed value.
func (v Value) IsError() bool { return v.typ == TError }

// NewValue constructs a Value without validation. Use NewLiteral for parsing.
func NewValue(typeName string, goValue any) Value {
	return Value{typ: typeName, val: goValue}
}

// NewNull returns the null typed value.
func NewNull() (Value, error) { return Value{typ: TNull, val: nil}, nil }

// NewLiteralAt 按语义级别解析带类型的字面量：v2 额外接受 int、uint（载体是 Go 的 int、uint），
// 其余类型与 v1 相同。
func NewLiteralAt(level capability.Level, typeName, raw string) (Value, error) {
	if level == capability.V2 {
		switch typeName {
		case TInt:
			n, err := strconv.ParseInt(raw, 10, 64)
			if err != nil {
				return Value{}, parseErr(typeName, raw, err)
			}
			return Value{typ: typeName, val: int(n)}, nil
		case TUint:
			n, err := strconv.ParseUint(raw, 10, 64)
			if err != nil {
				return Value{}, parseErr(typeName, raw, err)
			}
			return Value{typ: typeName, val: uint(n)}, nil
		}
	}
	return NewLiteral(typeName, raw)
}

// NewLiteral parses a typed literal value (TC-100~105, §2.5.1) under wflang/v1.
// The `raw` parameter is the string form carried in the typed literal JSON.
func NewLiteral(typeName, raw string) (Value, error) {
	switch typeName {
	case "int", "uint":
		return Value{}, werr.Newf(werr.CodeType,
			"platform-dependent type %q is not allowed; use int8/16/32/64 or uint8/16/32/64", typeName)
	case TInt8:
		n, err := strconv.ParseInt(raw, 10, 8)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: int8(n)}, nil
	case TInt16:
		n, err := strconv.ParseInt(raw, 10, 16)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: int16(n)}, nil
	case TInt32:
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: int32(n)}, nil
	case TInt64:
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: n}, nil
	case TUint8:
		n, err := strconv.ParseUint(raw, 10, 8)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: uint8(n)}, nil
	case TUint16:
		n, err := strconv.ParseUint(raw, 10, 16)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: uint16(n)}, nil
	case TUint32:
		n, err := strconv.ParseUint(raw, 10, 32)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: uint32(n)}, nil
	case TUint64:
		n, err := strconv.ParseUint(raw, 10, 64)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: n}, nil
	case TFloat32:
		n, err := strconv.ParseFloat(raw, 32)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: float32(n)}, nil
	case TFloat64:
		n, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return Value{}, parseErr(typeName, raw, err)
		}
		return Value{typ: typeName, val: n}, nil
	case TBoolean:
		switch raw {
		case "true":
			return Value{typ: typeName, val: true}, nil
		case "false":
			return Value{typ: typeName, val: false}, nil
		default:
			return Value{}, parseErr(typeName, raw, fmt.Errorf("expected true|false"))
		}
	case TString:
		return Value{typ: typeName, val: raw}, nil
	case TNull:
		return Value{typ: typeName, val: nil}, nil
	case TBigInt:
		bi, ok := new(big.Int).SetString(raw, 10)
		if !ok {
			return Value{}, parseErr(typeName, raw, fmt.Errorf("not a valid bigInt"))
		}
		return Value{typ: typeName, val: bi}, nil
	case TBigDecimal:
		// big.Rat accepts "1.000" and fractional forms "1/2".
		br, ok := new(big.Rat).SetString(raw)
		if !ok {
			return Value{}, parseErr(typeName, raw, fmt.Errorf("not a valid bigDecimal"))
		}
		return Value{typ: typeName, val: br}, nil
	default:
		// Custom literal constructor registered via RegisterLiteralConstructor
		// (LANGUAGE.md §4.5 BindOptions.Constructor / TC-360).
		if fn, ok := lookupLiteralConstructor(typeName); ok {
			gv, err := fn(raw)
			if err != nil {
				if le, ok := err.(*werr.LangError); ok {
					return Value{}, le
				}
				return Value{}, werr.Newf(werr.CodeType,
					"%s constructor failed for raw=%q: %v", typeName, raw, err)
			}
			return Value{typ: typeName, val: gv}, nil
		}
		return Value{}, werr.Newf(werr.CodeASTShape,
			"unsupported typed literal type %q", typeName)
	}
}

func parseErr(typ, raw string, cause error) *werr.LangError {
	e := werr.Newf(werr.CodeType, "cannot parse %q as %s: %v", raw, typ, cause)
	return e
}

// FuncType returns the language type name for a function value.
func FuncType(params, returns []string) string {
	return "func<(" + strings.Join(params, ",") + ")->" + strings.Join(returns, ",") + ">"
}

// IsFuncType reports whether name is a function type name func<(P...)->R...>.
func IsFuncType(name string) bool {
	return strings.HasPrefix(name, "func<(") && strings.HasSuffix(name, ">")
}

// ArrayType returns the language type name array<T>.
func ArrayType(elem string) string { return "array<" + elem + ">" }

// NewNilArray is the zero value of array<T>: a nil slice with the carrier type
// NewArray would use. It has length 0 and encodes as JSON null, like a nil
// Go slice.
func NewNilArray(elem string) Value { return NewNilArrayAt(capability.V1, elem) }

// NewNilArrayAt 按语义级别给 array<T> 的零值：v2 的 int、uint 元素有类型化的载体 []int、[]uint；
// v1 没有这两个类型，元素类型名 int、uint 的载体是 []any。
func NewNilArrayAt(level capability.Level, elem string) Value {
	carrier := reflect.ValueOf(buildTypedSlice(level, elem, nil))
	return Value{typ: ArrayType(elem), val: reflect.Zero(carrier.Type()).Interface()}
}

// NewArray builds an array<T> typed value. Every element's TypeName must match
// the declared element type (TC-014, TC-904).
func NewArray(elem string, elems []Value) (Value, error) {
	return NewArrayAt(capability.V1, elem, elems)
}

// NewArrayAt 按语义级别构造 array<T>（见 NewNilArrayAt）。
func NewArrayAt(level capability.Level, elem string, elems []Value) (Value, error) {
	for i, e := range elems {
		if elem != TAny && e.TypeName() != elem {
			return Value{}, werr.Newf(werr.CodeType,
				"array<%s> element %d has type %s", elem, i, e.TypeName())
		}
		if !arrayElemCarrierOK(level, elem, e.val) {
			return Value{}, werr.Newf(werr.CodeType,
				"array<%s> element %d has invalid Go carrier %T", elem, i, e.val)
		}
	}
	// Build a typed []T slice for well-known element types so Go consumers
	// get the same carrier they would get from the underlying Go type.
	goSlice := buildTypedSlice(level, elem, elems)
	return Value{typ: ArrayType(elem), val: goSlice}, nil
}

func arrayElemCarrierOK(level capability.Level, elem string, val any) bool {
	if level == capability.V2 {
		switch elem {
		case TInt:
			_, ok := val.(int)
			return ok
		case TUint:
			_, ok := val.(uint)
			return ok
		}
	}
	switch elem {
	case TAny:
		return true
	case TInt8:
		_, ok := val.(int8)
		return ok
	case TInt16:
		_, ok := val.(int16)
		return ok
	case TInt32:
		_, ok := val.(int32)
		return ok
	case TInt64:
		_, ok := val.(int64)
		return ok
	case TUint8:
		_, ok := val.(uint8)
		return ok
	case TUint16:
		_, ok := val.(uint16)
		return ok
	case TUint32:
		_, ok := val.(uint32)
		return ok
	case TUint64:
		_, ok := val.(uint64)
		return ok
	case TFloat32:
		_, ok := val.(float32)
		return ok
	case TFloat64:
		_, ok := val.(float64)
		return ok
	case TBoolean:
		_, ok := val.(bool)
		return ok
	case TString:
		_, ok := val.(string)
		return ok
	default:
		return true
	}
}

func buildTypedSlice(level capability.Level, elem string, elems []Value) any {
	if level == capability.V2 {
		switch elem {
		case TAny:
			// v2：any 槽位装箱，元素保留动态类型名（box.go）。
			out := make([]any, len(elems))
			for i, e := range elems {
				out[i] = BoxAny(e)
			}
			return out
		case TInt:
			out := make([]int, len(elems))
			for i, e := range elems {
				out[i] = e.val.(int)
			}
			return out
		case TUint:
			out := make([]uint, len(elems))
			for i, e := range elems {
				out[i] = e.val.(uint)
			}
			return out
		}
	}
	switch elem {
	case TInt8:
		out := make([]int8, len(elems))
		for i, e := range elems {
			out[i] = e.val.(int8)
		}
		return out
	case TInt16:
		out := make([]int16, len(elems))
		for i, e := range elems {
			out[i] = e.val.(int16)
		}
		return out
	case TInt32:
		out := make([]int32, len(elems))
		for i, e := range elems {
			out[i] = e.val.(int32)
		}
		return out
	case TInt64:
		out := make([]int64, len(elems))
		for i, e := range elems {
			out[i] = e.val.(int64)
		}
		return out
	case TUint8:
		out := make([]uint8, len(elems))
		for i, e := range elems {
			out[i] = e.val.(uint8)
		}
		return out
	case TUint16:
		out := make([]uint16, len(elems))
		for i, e := range elems {
			out[i] = e.val.(uint16)
		}
		return out
	case TUint32:
		out := make([]uint32, len(elems))
		for i, e := range elems {
			out[i] = e.val.(uint32)
		}
		return out
	case TUint64:
		out := make([]uint64, len(elems))
		for i, e := range elems {
			out[i] = e.val.(uint64)
		}
		return out
	case TFloat32:
		out := make([]float32, len(elems))
		for i, e := range elems {
			out[i] = e.val.(float32)
		}
		return out
	case TFloat64:
		out := make([]float64, len(elems))
		for i, e := range elems {
			out[i] = e.val.(float64)
		}
		return out
	case TBoolean:
		out := make([]bool, len(elems))
		for i, e := range elems {
			out[i] = e.val.(bool)
		}
		return out
	case TString:
		out := make([]string, len(elems))
		for i, e := range elems {
			out[i] = e.val.(string)
		}
		return out
	default:
		// Fallback to []any for unknown element types.
		out := make([]any, len(elems))
		for i, e := range elems {
			out[i] = e.val
		}
		return out
	}
}

// MapType returns map<K,V>.
func MapType(k, v string) string { return "map<" + k + "," + v + ">" }

// ChanType returns chan<T>.
func ChanType(elem string) string { return "chan<" + elem + ">" }

// TupleType returns tuple<...>.
func TupleType(elems []string) string {
	var sb strings.Builder
	sb.WriteString("tuple<")
	for i, e := range elems {
		if i > 0 {
			sb.WriteByte(',')
		}
		sb.WriteString(e)
	}
	sb.WriteByte('>')
	return sb.String()
}

// NewTuple constructs a first-class tuple while preserving every element's
// language type. A tuple is represented by its element carriers plus the
// corresponding tuple<T...> type name.
func NewTuple(values ...Value) Value {
	names := make([]string, len(values))
	carriers := make([]any, len(values))
	for i, value := range values {
		names[i] = value.TypeName()
		carriers[i] = value.Go()
	}
	return NewValue(TupleType(names), carriers)
}

// UnpackTuple returns the typed elements of a tuple value.
func UnpackTuple(value Value) ([]Value, bool) {
	names, ok := splitTupleType(value.TypeName())
	if !ok {
		return nil, false
	}
	carriers, ok := value.Go().([]any)
	if !ok || len(carriers) != len(names) {
		return nil, false
	}
	out := make([]Value, len(names))
	for i := range names {
		out[i] = NewValue(names[i], carriers[i])
	}
	return out, true
}

func splitTupleType(name string) ([]string, bool) {
	const prefix = "tuple<"
	if !strings.HasPrefix(name, prefix) || !strings.HasSuffix(name, ">") {
		return nil, false
	}
	inner := name[len(prefix) : len(name)-1]
	if inner == "" {
		return []string{}, true
	}
	depth := 0
	start := 0
	var out []string
	for i := 0; i < len(inner); i++ {
		switch inner[i] {
		case '<':
			depth++
		case '>':
			depth--
			if depth < 0 {
				return nil, false
			}
		case ',':
			if depth == 0 {
				if start == i {
					return nil, false
				}
				out = append(out, inner[start:i])
				start = i + 1
			}
		}
	}
	if depth != 0 || start == len(inner) {
		return nil, false
	}
	out = append(out, inner[start:])
	return out, true
}

// AutoHostTypeNameOf derives a stable type name for a Go value.
func AutoHostTypeNameOf(v any) string {
	if v == nil {
		return TNull
	}
	return AutoHostTypeName(reflect.TypeOf(v))
}

// AutoHostTypeName derives a stable type name for an unregistered Go type
// (LANGUAGE.md §2.1 / §4.2.2).
func AutoHostTypeName(rt reflect.Type) string {
	if rt == nil {
		return TNull
	}
	// Pointer: prepend *
	if rt.Kind() == reflect.Pointer {
		return "*" + fullTypeName(rt.Elem())
	}
	return fullTypeName(rt)
}

func fullTypeName(rt reflect.Type) string {
	if pkg := rt.PkgPath(); pkg != "" {
		return pkg + "." + rt.Name()
	}
	// Unnamed types (slice, map, interface{}, etc.) fall back to String().
	return rt.String()
}
