package runtime

import (
	"reflect"
	"strings"

	"github.com/donutnomad/wlang/ast"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// Arrays follow Go slice semantics: the carrier is a Go slice, element writes
// and sub-slices share its backing array, and arr.push appends like Go's
// append (reusing spare capacity).

// arrayCarrier returns the Go slice behind an array<T> value and its element
// type name.
func arrayCarrier(v types.Value) (reflect.Value, string, bool) {
	name := v.TypeName()
	if len(name) < 7 || name[:6] != "array<" || name[len(name)-1] != '>' {
		return reflect.Value{}, "", false
	}
	elem := name[6 : len(name)-1]
	rv := reflect.ValueOf(v.Go())
	if rv.Kind() != reflect.Slice || rv.Type() != reflect.TypeOf(types.NewNilArray(elem).Go()) {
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
	items, elem, ok := arrayCarrier(arrV)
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
	stored, ok := carrierElement(item, items.Type().Elem())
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
	if idxV.TypeName() != types.TInt64 {
		return 0, werr.Newf(werr.CodeType,
			"%s index must be int64, got %s", op, idxV.TypeName()).WithPath(c.Args[1].Path())
	}
	idx := idxV.Go().(int64)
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
	items, elem, ok := arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.get target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	idx, err := arrayIndex(e, c, "arr.get", items)
	if err != nil {
		return types.Value{}, err
	}
	return types.NewValue(elem, items.Index(idx).Interface()), nil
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
	items, elem, ok := arrayCarrier(arrV)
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
	stored, ok := carrierElement(item, items.Type().Elem())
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
	items, elem, ok := arrayCarrier(arrV)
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
	if lowV.TypeName() != types.TInt64 || highV.TypeName() != types.TInt64 {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.slice indexes must be int64, got %s and %s", lowV.TypeName(), highV.TypeName()).WithPath(c.Path())
	}
	low := lowV.Go().(int64)
	high := highV.Go().(int64)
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
			zero, err = zeroPrimitive(elem, path)
		} else {
			zero, err = e.registry.ZeroValue(elem, path)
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
	if s, ok := arrV.Go().(string); ok && arrV.TypeName() == types.TString {
		return types.NewValue(types.TInt64, int64(len(s))), nil
	}
	items, _, ok := arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.len target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	return types.NewValue(types.TInt64, int64(items.Len())), nil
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
	items, _, ok := arrayCarrier(arrV)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeType,
			"arr.cap target must be array, got %s", arrV.TypeName()).WithPath(c.Args[0].Path())
	}
	return types.NewValue(types.TInt64, int64(items.Cap())), nil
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
		n, ok := integerSize(v)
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
	carrier := reflect.TypeOf(types.NewNilArray(elem).Go())
	items := reflect.MakeSlice(carrier, int(length), int(capacity))
	if err := fillSpareZeros(e, items, 0, elem, c.Path()); err != nil {
		return types.Value{}, err
	}
	return types.NewValue(types.ArrayType(elem), items.Interface()), nil
}

// maxSliceLen bounds make's sizes before the budget check, so a uint64 size
// cannot wrap when converted; Go panics with the same messages.
const maxSliceLen = 1<<62 - 1

// integerSize is v as an int64 when v is any integer type. A uint64 above
// MaxInt64 reports maxSliceLen+1, which make rejects as out of range.
func integerSize(v types.Value) (int64, bool) {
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
		if n > maxSliceLen {
			return maxSliceLen + 1, true
		}
		return int64(n), true
	}
	return 0, false
}
