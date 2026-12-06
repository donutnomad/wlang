package runtime

import (
	"math"
	"reflect"
	"strings"

	"github.com/donutnomad/wlang/ast"
	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// Arrays follow Go slice semantics: the carrier is a Go slice, element writes
// and sub-slices share its backing array, and arr.push appends like Go's
// append (reusing spare capacity).

// arrayCarrier returns the Go slice behind an array<T> value and its element
// type name.
func arrayCarrier(level capability.Level, v types.Value) (reflect.Value, string, bool) {
	name := v.TypeName()
	if len(name) < 7 || name[:6] != "array<" || name[len(name)-1] != '>' {
		return reflect.Value{}, "", false
	}
	elem := name[6 : len(name)-1]
	rv := reflect.ValueOf(v.Go())
	if rv.Kind() != reflect.Slice || rv.Type() != reflect.TypeOf(types.NewNilArrayAt(level, elem).Go()) {
		return reflect.Value{}, "", false
	}
	return rv, elem, true
}

// carrierElement converts item into a value storable in a slice of type t.
func carrierElement(item types.Value, t reflect.Type) (reflect.Value, bool) {
	raw := item.Go()
	if raw == nil {
		return reflect.Zero(t), true
	}
	rv := reflect.ValueOf(raw)
	if rv.Type().AssignableTo(t) {
		return rv, true
	}
	return reflect.Value{}, false
}

// carrierElement 在 v2 的 any 槽位里装箱，其余与包级 carrierElement 相同。
func (e *Executor) carrierElement(elem string, item types.Value, t reflect.Type) (reflect.Value, bool) {
	if !e.boxesAny(elem) {
		return carrierElement(item, t)
	}
	boxed := types.BoxAny(item)
	if boxed == nil {
		return reflect.Zero(t), true
	}
	rv := reflect.ValueOf(boxed)
	if rv.Type().AssignableTo(t) {
		return rv, true
	}
	return reflect.Value{}, false
}

func arrayPush(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 2 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.push expects (arrayVar, value), got %d args", len(c.Args)).WithPath(c.Path())
	}
	target, ok := c.Args[0].(*ast.Var)
	if !ok || target.Name == "" || strings.Contains(target.Name, ".") {
		return types.Value{}, werr.New(werr.CodeASTShape,
			"arr.push first argument must be a variable").WithPath(c.Args[0].Path())
	}
	arrV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	items, elem, ok := e.arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.push target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	if e.budget.MaxArrayLength > 0 && items.Len()+1 > e.budget.MaxArrayLength {
		return types.Value{}, werr.Newf(werr.CodeBudget,
			"MaxArrayLength exceeded (%d)", e.budget.MaxArrayLength).WithPath(c.Path())
	}
	item, err := e.Eval(c.Args[1])
	if err != nil {
		return types.Value{}, err
	}
	item = e.coerceAssign(elem, item)
	stored, ok := e.carrierElement(elem, item, items.Type().Elem())
	if !ok || !e.valueAssignableTo(item, elem) {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.push element expects %s, got %s", elem, item.TypeName()).WithPath(c.Args[1].Path())
	}
	newArr := types.NewValue(arrV.TypeName(), reflect.Append(items, stored).Interface())
	if err := e.scope.Set(target.Name, newArr); err != nil {
		if le, ok := err.(*werr.LangError); ok {
			return types.Value{}, le.WithPath(c.Args[0].Path())
		}
		return types.Value{}, err
	}
	null, _ := types.NewNull()
	return null, nil
}

func arrayIndex(e *Executor, c *ast.Call, op string, items reflect.Value) (int, error) {
	idxV, err := e.Eval(c.Args[1])
	if err != nil {
		return 0, err
	}
	idx, ok := e.integerOperand(idxV)
	if !ok {
		return 0, werr.Newf(werr.CodeType,
			"%s index must be an integer, got %s", op, idxV.TypeName()).WithPath(c.Args[1].Path())
	}
	if idx < 0 || idx >= int64(items.Len()) {
		return 0, werr.Newf(werr.CodeRuntime,
			"%s index %d out of range [0,%d)", op, idx, items.Len()).WithPath(c.Args[1].Path())
	}
	return int(idx), nil
}

func arrayGet(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 2 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.get expects (array, index), got %d args", len(c.Args)).WithPath(c.Path())
	}
	arrV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	items, elem, ok := e.arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.get target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	idx, err := arrayIndex(e, c, "arr.get", items)
	if err != nil {
		return types.Value{}, err
	}
	return e.slotValue(elem, items.Index(idx).Interface()), nil
}

func arraySet(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 3 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.set expects (arrayVar, index, value), got %d args", len(c.Args)).WithPath(c.Path())
	}
	target, ok := c.Args[0].(*ast.Var)
	if !ok || target.Name == "" || strings.Contains(target.Name, ".") {
		return types.Value{}, werr.New(werr.CodeASTShape,
			"arr.set first argument must be a variable").WithPath(c.Args[0].Path())
	}
	arrV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	items, elem, ok := e.arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.set target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	idx, err := arrayIndex(e, c, "arr.set", items)
	if err != nil {
		return types.Value{}, err
	}
	item, err := e.Eval(c.Args[2])
	if err != nil {
		return types.Value{}, err
	}
	item = e.coerceAssign(elem, item)
	stored, ok := e.carrierElement(elem, item, items.Type().Elem())
	if !ok || !e.valueAssignableTo(item, elem) {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.set element expects %s, got %s", elem, item.TypeName()).WithPath(c.Args[2].Path())
	}
	items.Index(idx).Set(stored)
	null, _ := types.NewNull()
	return null, nil
}

// arraySlice is Go's xs[low:high]: the result shares xs's backing array and
// high may reach into spare capacity.
func arraySlice(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 3 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.slice expects (array, low, high), got %d args", len(c.Args)).WithPath(c.Path())
	}
	arrV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	items, elem, ok := e.arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.slice target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	lowV, err := e.Eval(c.Args[1])
	if err != nil {
		return types.Value{}, err
	}
	highV, err := e.Eval(c.Args[2])
	if err != nil {
		return types.Value{}, err
	}
	low, lowOK := e.integerOperand(lowV)
	high, highOK := e.integerOperand(highV)
	if !lowOK || !highOK {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.slice indexes must be integers, got %s and %s", lowV.TypeName(), highV.TypeName()).WithPath(c.Path())
	}
	if low < 0 || high < low || high > int64(items.Cap()) {
		return types.Value{}, werr.Newf(werr.CodeRuntime,
			"arr.slice indexes [%d:%d] out of range [0:%d]", low, high, items.Cap()).WithPath(c.Path())
	}
	if err := fillSpareZeros(e, items.Slice(0, int(high)), items.Len(), elem, c.Path()); err != nil {
		return types.Value{}, err
	}
	return types.NewValue(arrV.TypeName(), items.Slice(int(low), int(high)).Interface()), nil
}

// fillSpareZeros gives the unset slots of items[from:] their language zero
// value. Spare capacity (make's c, or what append over-allocates) holds Go
// zero values; for elements carried as interface or pointer (records, nested
// arrays and maps) that is nil, while Go reads a zero struct. Slots already
// written through another slice of the same backing array are kept.
func fillSpareZeros(e *Executor, items reflect.Value, from int, elem, path string) error {
	if kind := items.Type().Elem().Kind(); kind != reflect.Interface && kind != reflect.Pointer {
		return nil
	}
	if elem == types.TAny || strings.HasPrefix(elem, "*") || types.IsFuncType(elem) {
		return nil // nil is the zero value
	}
	for i := from; i < items.Len(); i++ {
		slot := items.Index(i)
		if !slot.IsNil() {
			continue
		}
		var zero types.Value
		var err error
		if e.registry == nil {
			zero, err = zeroPrimitiveAt(e.Level(), elem, path)
		} else {
			zero, err = e.registryZero(elem, path)
		}
		if err != nil {
			return err
		}
		stored, ok := carrierElement(zero, items.Type().Elem())
		if !ok {
			return werr.Newf(werr.CodeType,
				"zero %s does not fit array<%s>", zero.TypeName(), elem).WithPath(path)
		}
		slot.Set(stored)
	}
	return nil
}

// arrayLen is Go's len for arrays and strings (bytes).
func arrayLen(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 1 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.len expects (array), got %d args", len(c.Args)).WithPath(c.Path())
	}
	arrV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	if s, ok := arrV.Go().(string); ok && e.stripNamed(arrV).TypeName() == types.TString {
		return e.intResult(len(s)), nil
	}
	items, _, ok := e.arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.len target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	return e.intResult(items.Len()), nil
}

// arrayCap is Go's cap for arrays: the capacity of the backing slice.
func arrayCap(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 1 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.cap expects (array), got %d args", len(c.Args)).WithPath(c.Path())
	}
	arrV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	items, _, ok := e.arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.cap target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	return e.intResult(items.Cap()), nil
}

// arrayMake is Go's make([]T, n, c): n zero elements backed by an array of
// capacity c (c defaults to n). The spare capacity is reachable through
// arr.slice and reused by arr.push, like Go.
func arrayMake(e *Executor, c *ast.Call) (types.Value, error) {
	if len(c.Args) != 2 && len(c.Args) != 3 {
		return types.Value{}, werr.Newf(werr.CodeASTShape,
			"arr.make expects (elemType, len[, cap]), got %d args", len(c.Args)).WithPath(c.Path())
	}
	elemV, err := e.Eval(c.Args[0])
	if err != nil {
		return types.Value{}, err
	}
	elem, ok := elemV.Go().(string)
	if !ok || elemV.TypeName() != types.TString || elem == "" {
		return types.Value{}, werr.New(werr.CodeASTShape,
			"arr.make element type must be a string literal").WithPath(c.Args[0].Path())
	}
	sizes := make([]int64, 0, 2)
	for _, arg := range c.Args[1:] {
		v, err := e.Eval(arg)
		if err != nil {
			return types.Value{}, err
		}
		n, ok := e.integerOperand(v)
		if !ok {
			return types.Value{}, werr.Newf(werr.CodeType,
				"arr.make sizes must be integers, got %s", v.TypeName()).WithPath(arg.Path())
		}
		sizes = append(sizes, n)
	}
	length, capacity := sizes[0], sizes[0]
	if len(sizes) == 2 {
		capacity = sizes[1]
	}
	if length < 0 || length > maxSliceLen {
		return types.Value{}, werr.New(werr.CodeRuntime, "makeslice: len out of range").WithPath(c.Path())
	}
	if capacity < length || capacity > maxSliceLen {
		return types.Value{}, werr.New(werr.CodeRuntime, "makeslice: cap out of range").WithPath(c.Path())
	}
	if e.budget.MaxArrayLength > 0 && capacity > int64(e.budget.MaxArrayLength) {
		return types.Value{}, werr.Newf(werr.CodeBudget,
			"MaxArrayLength exceeded (%d)", e.budget.MaxArrayLength).WithPath(c.Path())
	}
	carrier := reflect.TypeOf(types.NewNilArrayAt(e.Level(), elem).Go())
	items := reflect.MakeSlice(carrier, int(length), int(capacity))
	if err := fillSpareZeros(e, items, 0, elem, c.Path()); err != nil {
		return types.Value{}, err
	}
	return types.NewValue(types.ArrayType(elem), items.Interface()), nil
}

// maxSliceLen bounds make's sizes before the budget check; Go panics with the
// same messages for sizes it cannot allocate.
const maxSliceLen = 1<<62 - 1

// integerOperand 是 v 作为 int64：v2 的 int、uint 载体（Go 的 int、uint）也接受，v1 没有这两个类型。
func (e *Executor) integerOperand(v types.Value) (int64, bool) {
	if e.Level() == capability.V2 {
		switch n := v.Go().(type) {
		case int:
			return int64(n), true
		case uint:
			if uint64(n) > math.MaxInt64 {
				return math.MaxInt64, true
			}
			return int64(n), true
		}
	}
	return integerOperand(v)
}

// integerOperand is v as an int64 when v has any integer type, so sizes,
// indexes and loop bounds accept int8..int64 and uint8..uint64 like Go. A
// uint64 above MaxInt64 reports MaxInt64: it is out of range for every
// slice, make size and loop bound.
func integerOperand(v types.Value) (int64, bool) {
	switch n := v.Go().(type) {
	case int8:
		return int64(n), true
	case int16:
		return int64(n), true
	case int32:
		return int64(n), true
	case int64:
		return n, true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case uint64:
		if n > math.MaxInt64 {
			return math.MaxInt64, true
		}
		return int64(n), true
	}
	return 0, false
}

// integerValue is n as a value of the integer type typ (n fits typ).
func integerValue(typ string, n int64) types.Value {
	switch typ {
	case types.TInt8:
		return types.NewValue(typ, int8(n))
	case types.TInt16:
		return types.NewValue(typ, int16(n))
	case types.TInt32:
		return types.NewValue(typ, int32(n))
	case types.TUint8:
		return types.NewValue(typ, uint8(n))
	case types.TUint16:
		return types.NewValue(typ, uint16(n))
	case types.TUint32:
		return types.NewValue(typ, uint32(n))
	case types.TUint64:
		return types.NewValue(typ, uint64(n))
	case types.TInt:
		return types.NewValue(typ, int(n))
	case types.TUint:
		return types.NewValue(typ, uint(n))
	}
	return types.NewValue(types.TInt64, n)
}
