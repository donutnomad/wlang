// Package runtime implements program execution (LANGUAGE.md §2.3, §2.4, §3).
package runtime

import (
	"reflect"
	"strconv"
	"strings"

	"github.com/donutnomad/wlang/capability"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// varBinding records a runtime variable.
type varBinding struct {
	val      types.Value
	writable bool
	// declaredType is "" when free, otherwise the declared static type.
	declaredType string
}

// deferredCall captures a host call with its receiver/arguments snapshot, to
// be executed in LIFO order when the enclosing function frame returns
// (LANGUAGE.md §3.3).
type deferredCall struct {
	op     string
	recv   types.Value
	args   []types.Value
	fn     types.Value
	fnArgs []types.Value
	path   string
	kind   deferredCallKind
}

type deferredCallKind int

const (
	deferredHostCall deferredCallKind = iota
	deferredFuncCall
)

// Scope is a single lexical scope frame (§2.3).
type Scope struct {
	parent    *Scope
	vars      map[string]*varBinding
	deferred  []deferredCall
	validator valueValidator
	frameRoot bool
	frameName string
	callPath  string
	caller    *Scope
}

type valueValidator interface {
	Descriptor(name string) (types.TypeDescriptor, bool)
	ValidateValue(typeName string, value types.Value, path string) error
}

// NewScope creates an empty root scope.
func NewScope() *Scope {
	return &Scope{vars: map[string]*varBinding{}, frameRoot: true, frameName: "main"}
}

// Push returns a child scope.
func (s *Scope) Push() *Scope {
	return &Scope{parent: s, vars: map[string]*varBinding{}, validator: s.validator}
}

func (s *Scope) pushFrame(name, callPath string, caller *Scope) *Scope {
	return &Scope{
		parent: s, vars: map[string]*varBinding{}, frameRoot: true,
		frameName: name, callPath: callPath, caller: caller, validator: s.validator,
	}
}

func (s *Scope) setValueValidator(validator valueValidator) {
	for current := s; current != nil; current = current.parent {
		current.validator = validator
	}
}

// PushDeferred records a deferred host call on the nearest function frame.
func (s *Scope) PushDeferred(op string, recv types.Value, args []types.Value, path string) {
	frame := s.deferFrame()
	frame.deferred = append(frame.deferred, deferredCall{
		op: op, recv: recv, args: args, path: path, kind: deferredHostCall,
	})
}

// PushDeferredFunc records a deferred function call on the nearest function
// frame.
func (s *Scope) PushDeferredFunc(fn types.Value, args []types.Value, path string) {
	frame := s.deferFrame()
	frame.deferred = append(frame.deferred, deferredCall{
		fn: fn, fnArgs: args, path: path, kind: deferredFuncCall,
	})
}

// deferFrame returns the nearest function frame. Lexical blocks only carry
// bindings: a defer belongs to the function invocation that registered it.
// The top-level program and a routine body each have their own root frame.
func (s *Scope) deferFrame() *Scope {
	for cur := s; cur != nil; cur = cur.parent {
		if cur.frameRoot {
			return cur
		}
	}
	return s
}

// PopDeferred returns the deferred calls slice in LIFO order and clears it.
func (s *Scope) PopDeferred() []deferredCall {
	if len(s.deferred) == 0 {
		return nil
	}
	out := make([]deferredCall, len(s.deferred))
	for i, d := range s.deferred {
		out[len(s.deferred)-1-i] = d
	}
	s.deferred = nil
	return out
}

// Pop returns the parent scope (used when leaving a block). The current scope
// is discarded, so any variables created here do not leak upward (TC-196).
func (s *Scope) Pop() *Scope { return s.parent }

// Let defines a new variable in the current scope (always writable locally).
// A record value is copied: every binding owns its struct value as in Go.
func (s *Scope) Let(name string, v types.Value, declaredType string) {
	s.vars[name] = &varBinding{val: types.CopyValue(v), writable: true, declaredType: declaredType}
}

// LetReadOnly defines a read-only variable (used for top-level injection).
func (s *Scope) LetReadOnly(name string, v types.Value) {
	s.vars[name] = &varBinding{val: v, writable: false}
}

// LetWritable defines a top-level writable variable.
func (s *Scope) LetWritable(name string, v types.Value) {
	s.vars[name] = &varBinding{val: v, writable: true}
}

// AllVars returns a snapshot of variables visible from this scope.
// Child bindings override parent bindings with the same name.
func (s *Scope) AllVars() map[string]types.Value {
	out := map[string]types.Value{}
	var chain []*Scope
	for cur := s; cur != nil; cur = cur.parent {
		chain = append(chain, cur)
	}
	for i := len(chain) - 1; i >= 0; i-- {
		for name, binding := range chain[i].vars {
			out[name] = binding.val
		}
	}
	return out
}

// FrameVars returns variables declared in the current function invocation.
// Captured bindings stay reachable for evaluation while debugger views remain
// scoped to the active call frame.
func (s *Scope) FrameVars() map[string]types.Value {
	out := map[string]types.Value{}
	var chain []*Scope
	for cur := s; cur != nil; cur = cur.parent {
		chain = append(chain, cur)
		if cur.frameRoot {
			break
		}
	}
	for i := len(chain) - 1; i >= 0; i-- {
		for name, binding := range chain[i].vars {
			out[name] = binding.val
		}
	}
	return out
}

// DebugFrame describes one lexical function frame for step-level debuggers.
type DebugFrame struct {
	Name  string
	Path  string
	Scope *Scope
}

// DebugFrames returns frames from the active function outward. Each frame
// keeps the scope needed for an independent variables snapshot.
func (s *Scope) DebugFrames(currentPath string) []DebugFrame {
	var frames []DebugFrame
	frameScope := s
	path := currentPath
	for frameScope != nil {
		root := frameScope
		for root != nil && !root.frameRoot {
			root = root.parent
		}
		if root == nil {
			break
		}
		name := root.frameName
		if name == "" {
			name = "closure"
		}
		frames = append(frames, DebugFrame{Name: name, Path: path, Scope: frameScope})
		path = root.callPath
		frameScope = root.caller
	}
	return frames
}

// Set searches outward and updates the binding. Returns E_READONLY_VAR / E_SYMBOL.
func (s *Scope) Set(name string, v types.Value) error {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.vars[name]; ok {
			if !b.writable {
				return werr.Newf(werr.CodeReadonlyVar,
					"cannot assign to read-only variable %q", name)
			}
			if b.declaredType != "" && b.declaredType != v.TypeName() {
				return werr.Newf(werr.CodeType,
					"variable %q declared as %s, got %s",
					name, b.declaredType, v.TypeName())
			}
			b.val = types.CopyValue(v)
			return nil
		}
	}
	if strings.Contains(name, ".") {
		return s.setPath(name, v)
	}
	return werr.Newf(werr.CodeSymbol, "variable %q not defined", name)
}

func (s *Scope) setPath(path string, v types.Value) error {
	segs := strings.Split(path, ".")
	if len(segs) < 2 || segs[0] == "" {
		return werr.Newf(werr.CodeSymbol, "variable path %q not defined", path)
	}
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.vars[segs[0]]; ok {
			if !b.writable {
				return werr.Newf(werr.CodeReadonlyVar,
					"cannot assign to read-only variable %q", segs[0])
			}
			if record, ok := types.AsRecord(b.val); ok {
				if err := setRecordPath(s.validator, record, segs[1:], v, path); err != nil {
					return err
				}
				return nil
			}
			next, err := setGoPath(b.val.Go(), segs[1:], v.Go())
			if err != nil {
				return err
			}
			b.val = types.NewValue(b.val.TypeName(), next)
			return nil
		}
	}
	return werr.Newf(werr.CodeSymbol, "variable %q not defined", segs[0])
}

func setRecordPath(validator valueValidator, record *types.Record, segs []string, value types.Value, path string) error {
	if len(segs) == 0 {
		return werr.New(werr.CodeSymbol, "record field path is empty")
	}
	var fieldDescriptor types.FieldDescriptor
	if validator != nil {
		descriptor, ok := validator.Descriptor(record.TypeName())
		if !ok || descriptor.Kind != types.TypeKindRecord {
			return werr.Newf(werr.CodeType, "record type %q has no record descriptor", record.TypeName())
		}
		var found bool
		for _, field := range descriptor.Fields {
			if field.GoName == segs[0] || field.JSONName == segs[0] {
				fieldDescriptor = field
				found = true
				break
			}
		}
		if !found {
			return werr.Newf(werr.CodeSymbol, "record field %q not found", segs[0])
		}
	}
	if len(segs) == 1 {
		if validator != nil {
			if c, ok := validator.(valueCoercer); ok {
				value = c.CoerceAssign(fieldDescriptor.TypeID, value)
			}
			if err := validator.ValidateValue(fieldDescriptor.TypeID, value, path); err != nil {
				return err
			}
		}
		if !record.SetField(segs[0], types.CopyValue(value)) {
			return werr.Newf(werr.CodeSymbol, "record field %q not found", segs[0])
		}
		return nil
	}
	field, ok := record.Field(segs[0])
	if !ok {
		return werr.Newf(werr.CodeSymbol, "record field %q not found", segs[0])
	}
	nested, ok := types.AsRecord(field)
	if !ok {
		return werr.Newf(werr.CodeType, "record field %q does not contain a record", segs[0])
	}
	return setRecordPath(validator, nested, segs[1:], value, path)
}

func setGoPath(root any, segs []string, next any) (any, error) {
	if len(segs) == 0 {
		return next, nil
	}
	if root == nil {
		return nil, werr.New(werr.CodeNilReceiver, "cannot assign through nil value")
	}
	rv := reflect.ValueOf(root)
	updated, err := setReflectPath(rv, segs, next)
	if err != nil {
		return nil, err
	}
	return updated.Interface(), nil
}

func setReflectPath(rv reflect.Value, segs []string, next any) (reflect.Value, error) {
	for rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return reflect.Value{}, werr.New(werr.CodeNilReceiver, "cannot assign through nil interface")
		}
		rv = rv.Elem()
	}
	if rv.Kind() == reflect.Pointer {
		if rv.IsNil() {
			return reflect.Value{}, werr.New(werr.CodeNilReceiver, "cannot assign through nil pointer")
		}
		if len(segs) == 0 {
			if err := assignReflect(rv, next); err != nil {
				return reflect.Value{}, err
			}
			return rv, nil
		}
		_, err := setReflectPath(rv.Elem(), segs, next)
		return rv, err
	}
	if len(segs) == 0 {
		if !rv.CanSet() {
			copy := reflect.New(rv.Type()).Elem()
			copy.Set(rv)
			rv = copy
		}
		if err := assignReflect(rv, next); err != nil {
			return reflect.Value{}, err
		}
		return rv, nil
	}
	if !rv.CanSet() {
		copy := reflect.New(rv.Type()).Elem()
		copy.Set(rv)
		rv = copy
	}
	seg := segs[0]
	switch rv.Kind() {
	case reflect.Struct:
		field := structFieldByPathSegment(rv, seg)
		if !field.IsValid() {
			return reflect.Value{}, werr.Newf(werr.CodeSymbol, "field %q not found", seg)
		}
		if len(segs) == 1 {
			if err := assignReflect(field, next); err != nil {
				return reflect.Value{}, err
			}
			return rv, nil
		}
		updated, err := setReflectPath(field, segs[1:], next)
		if err != nil {
			return reflect.Value{}, err
		}
		if field.CanSet() && updated.Type().AssignableTo(field.Type()) {
			field.Set(updated)
		}
		return rv, nil
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return reflect.Value{}, werr.Newf(werr.CodeType, "map path key must be string, got %s", rv.Type().Key())
		}
		key := reflect.ValueOf(seg).Convert(rv.Type().Key())
		if len(segs) == 1 {
			val, err := reflectValueFor(next, rv.Type().Elem())
			if err != nil {
				return reflect.Value{}, err
			}
			rv.SetMapIndex(key, val)
			return rv, nil
		}
		cur := rv.MapIndex(key)
		if !cur.IsValid() {
			return reflect.Value{}, werr.Newf(werr.CodeSymbol, "map key %q not found", seg)
		}
		updated, err := setReflectPath(cur, segs[1:], next)
		if err != nil {
			return reflect.Value{}, err
		}
		if updated.Type().AssignableTo(rv.Type().Elem()) {
			rv.SetMapIndex(key, updated)
		}
		return rv, nil
	case reflect.Slice, reflect.Array:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= rv.Len() {
			return reflect.Value{}, werr.Newf(werr.CodeRuntime, "index %q out of range", seg)
		}
		elem := rv.Index(idx)
		if len(segs) == 1 {
			if err := assignReflect(elem, next); err != nil {
				return reflect.Value{}, err
			}
			return rv, nil
		}
		_, err = setReflectPath(elem, segs[1:], next)
		return rv, err
	}
	return reflect.Value{}, werr.Newf(werr.CodeType, "cannot assign through %s", rv.Kind())
}

func structFieldByPathSegment(rv reflect.Value, seg string) reflect.Value {
	rt := rv.Type()
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		tag := sf.Tag.Get("json")
		if tag == "-" {
			continue
		}
		if strings.SplitN(tag, ",", 2)[0] == seg {
			return rv.Field(i)
		}
	}
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		if !sf.IsExported() {
			continue
		}
		if sf.Name == seg && strings.SplitN(sf.Tag.Get("json"), ",", 2)[0] != "-" {
			return rv.Field(i)
		}
	}
	return reflect.Value{}
}

func assignReflect(dst reflect.Value, next any) error {
	val, err := reflectValueFor(next, dst.Type())
	if err != nil {
		return err
	}
	if !dst.CanSet() {
		return werr.Newf(werr.CodeReadonlyVar, "cannot assign to non-settable %s", dst.Type())
	}
	dst.Set(val)
	return nil
}

func reflectValueFor(next any, target reflect.Type) (reflect.Value, error) {
	if next == nil {
		switch target.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
			return reflect.Zero(target), nil
		default:
			return reflect.Value{}, werr.Newf(werr.CodeType, "cannot assign null to %s", target)
		}
	}
	val := reflect.ValueOf(next)
	if val.Type().AssignableTo(target) {
		return val, nil
	}
	if val.Type().ConvertibleTo(target) {
		return val.Convert(target), nil
	}
	return reflect.Value{}, werr.Newf(werr.CodeType, "cannot assign %s to %s", val.Type(), target)
}

// Lookup looks up a variable (without descending into paths).
func (s *Scope) Lookup(name string) (types.Value, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.vars[name]; ok {
			return b.val, true
		}
	}
	return types.Value{}, false
}

// localValue returns a binding declared directly on this scope. Named result
// parameters live on the function frame root; reading them must ignore
// same-named block locals.
func (s *Scope) localValue(name string) (types.Value, bool) {
	b, ok := s.vars[name]
	if !ok {
		return types.Value{}, false
	}
	return b.val, true
}

// setLocal writes a binding declared directly on this scope without searching
// outward. Return statements use it to assign named result parameters even
// when an inner block shadows the same name.
func (s *Scope) setLocal(name string, v types.Value, path string) error {
	b, ok := s.vars[name]
	if !ok {
		return werr.Newf(werr.CodeSymbol,
			"named return variable %q not found", name).WithPath(path)
	}
	if !b.writable {
		return werr.Newf(werr.CodeReadonlyVar,
			"named return variable %q is read-only", name).WithPath(path)
	}
	b.val = v
	return nil
}

// LookupBinding returns the value and assignment permission for a variable.
func (s *Scope) LookupBinding(name string) (types.Value, bool, bool) {
	for cur := s; cur != nil; cur = cur.parent {
		if b, ok := cur.vars[name]; ok {
			return b.val, b.writable, true
		}
	}
	return types.Value{}, false, false
}

// LookupPath evaluates a dotted path against the current scope (§2.3).
// Returns found=false when any segment is missing; caller may apply defaults.
func (s *Scope) LookupPath(path string) (types.Value, bool) {
	return s.LookupPathAt(capability.V1, path)
}

// LookupPathAt 与 LookupPath 相同，路径取到的宿主 Go 值按 level 打类型名（v2 的 int 是 int）。
func (s *Scope) LookupPathAt(level capability.Level, path string) (types.Value, bool) {
	if path == "" {
		return types.Value{}, false
	}
	segs := strings.Split(path, ".")
	v, ok := s.Lookup(segs[0])
	if !ok {
		return types.Value{}, false
	}
	// Single-segment path: return the stored value directly so its language
	// type name (e.g. `error`) is preserved.
	if len(segs) == 1 {
		return v, true
	}
	var cur any = v
	for _, seg := range segs[1:] {
		if typed, ok := cur.(types.Value); ok {
			cur = typed.Go()
		}
		nxt, ok := accessSegment(cur, seg)
		if !ok {
			return types.Value{}, false
		}
		cur = nxt
	}
	if typed, ok := cur.(types.Value); ok {
		return typed, true
	}
	return wrapGoAt(level, cur), true
}

// accessSegment applies one path segment to a Go value.
func accessSegment(cur any, seg string) (any, bool) {
	if cur == nil {
		return nil, false
	}
	if record, ok := cur.(*types.Record); ok {
		return record.Field(seg)
	}
	rv := reflect.ValueOf(cur)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return nil, false
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Map:
		// Map keys are always strings (TC-272).
		if rv.Type().Key().Kind() != reflect.String {
			return nil, false
		}
		v := rv.MapIndex(reflect.ValueOf(seg))
		if !v.IsValid() {
			return nil, false
		}
		return v.Interface(), true
	case reflect.Slice, reflect.Array:
		idx, err := strconv.Atoi(seg)
		if err != nil || idx < 0 || idx >= rv.Len() {
			return nil, false
		}
		return rv.Index(idx).Interface(), true
	case reflect.Struct:
		// Match by json tag first, then exported field name (case-sensitive, TC-275).
		rt := rv.Type()
		for i := 0; i < rt.NumField(); i++ {
			sf := rt.Field(i)
			if !sf.IsExported() {
				continue
			}
			tag := sf.Tag.Get("json")
			if tag == "-" {
				continue
			}
			tagName := strings.SplitN(tag, ",", 2)[0]
			if tagName == seg {
				return rv.Field(i).Interface(), true
			}
		}
		for i := 0; i < rt.NumField(); i++ {
			sf := rt.Field(i)
			if !sf.IsExported() {
				continue
			}
			if sf.Name == seg {
				// Check json:"-" blocking
				if strings.SplitN(sf.Tag.Get("json"), ",", 2)[0] == "-" {
					return nil, false
				}
				return rv.Field(i).Interface(), true
			}
		}
	}
	return nil, false
}

// wrapGoAt 与 wrapGo 相同，v2 下 Go 的 int、uint 是独立的 int、uint 类型（v1 的 int 折成 int64）。
func wrapGoAt(level capability.Level, g any) types.Value {
	if level == capability.V2 {
		switch x := g.(type) {
		case int:
			return types.NewValue(types.TInt, x)
		case uint:
			return types.NewValue(types.TUint, x)
		}
	}
	return wrapGo(g)
}

// wrapGo attempts to wrap a Go value in a typed Value.
func wrapGo(g any) types.Value {
	if g == nil {
		v, _ := types.NewNull()
		return v
	}
	switch x := g.(type) {
	case types.Value:
		return x
	case int8:
		return types.NewValue(types.TInt8, x)
	case int16:
		return types.NewValue(types.TInt16, x)
	case int32:
		return types.NewValue(types.TInt32, x)
	case int64:
		return types.NewValue(types.TInt64, x)
	case uint8:
		return types.NewValue(types.TUint8, x)
	case uint16:
		return types.NewValue(types.TUint16, x)
	case uint32:
		return types.NewValue(types.TUint32, x)
	case uint64:
		return types.NewValue(types.TUint64, x)
	case float32:
		return types.NewValue(types.TFloat32, x)
	case float64:
		return types.NewValue(types.TFloat64, x)
	case bool:
		return types.NewValue(types.TBoolean, x)
	case string:
		return types.NewValue(types.TString, x)
	case int:
		// Host side ints collapse to int64 for safety.
		return types.NewValue(types.TInt64, int64(x))
	}
	// Auto host type: use reflect to derive name
	rt := reflect.TypeOf(g)
	return types.NewValue(types.AutoHostTypeName(rt), g)
}
