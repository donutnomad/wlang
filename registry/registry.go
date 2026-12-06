// Package registry is the wflang host registry (LANGUAGE.md §5.3/§7.4).
package registry

import (
	"context"
	"encoding/json"
	"github.com/donutnomad/wlang/capability"
	"reflect"
	"sort"
	"strings"
	"sync"

	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// ParamSpec describes one parameter of a host function.
type ParamSpec struct {
	Name string
	Type string
}

// Env is the runtime environment injected into host functions whose first
// (or first-after-ctx) parameter is of this type (LANGUAGE.md §5.3). The
// language argument list does NOT include env — the runtime fills it in.
type Env struct {
	// Caps is the set of granted capability names for the current execution.
	Caps map[string]bool
	// Path is the JSON Pointer of the call site, useful for diagnostics.
	Path string
}

var envType = reflect.TypeOf((*Env)(nil)).Elem()

// FuncSpec describes a host-callable function entry.
type FuncSpec struct {
	GoName        string
	Params        []ParamSpec
	ReturnTypes   []string
	Pure          bool
	Deterministic bool
	Capabilities  []string
	// Deprecated, when non-empty, signals the lint pass to emit L_DEPRECATED
	// (LANGUAGE.md §13.2). The string is the migration guidance shown to users.
	Deprecated string
	Impl       any
	// ImplV2 是 wflang/v2 程序调用时用的实现，签名必须与 Impl 相同；不设置时两个级别都用 Impl。
	// 结果随语义级别不同的宿主函数（例如 val.TypeOf 在 v2 里区分 int 与 int64）用它，v1 的结果不变。
	ImplV2 any
	// Guard, when set, runs before Impl with the call's arguments (variadic
	// ones spread out) and the execution's limits. It computes the size of the
	// result from the arguments and returns an E_BUDGET error for a result
	// over the limits, so the call fails before the result is allocated.
	Guard func(limits types.Limits, args []any) error
}

// PackageSpec describes a package of functions.
type PackageSpec struct {
	Functions []FuncSpec
}

// Registry owns host bindings.
type Registry struct {
	mu       sync.RWMutex
	packages map[string]*boundPackage
	types    map[string]*boundType
	symbols  map[string]types.Value
	// symbolSources 保存绑定的原始 Go 值，ResolveSymbolAt 在 v2 下按 v2 的类型名映射重新包装
	// （Go 的 int 常量与函数签名里的 int 是独立的 int 类型）。
	symbolSources      map[string]any
	descriptors        map[string]types.TypeDescriptor
	descriptorNameToID map[string]string
	// underlyingCache 缓存 UnderlyingAt 的结果（键是 underlyingKey）。alias descriptor 绑定后不可变
	// （同 ID 的不同定义在绑定时报冲突），所以只缓存命中的结果。
	underlyingCache sync.Map
}

// New returns an empty Registry.
func New() *Registry {
	return &Registry{
		packages:           map[string]*boundPackage{},
		types:              map[string]*boundType{},
		symbols:            map[string]types.Value{},
		symbolSources:      map[string]any{},
		descriptors:        map[string]types.TypeDescriptor{},
		descriptorNameToID: map[string]string{},
	}
}

const (
	maxDescriptorCount  = 1024
	maxDescriptorDepth  = 64
	maxDescriptorFields = 4096
	// Bounds the fully expanded zero carrier for records and fixed arrays.
	maxDescriptorZeroValues = int64(1 << 20)
)

// BindDescriptors validates and installs a self-contained serializable type
// graph. Rebinding an identical descriptor is idempotent; conflicting IDs or
// language names fail before execution starts.
func (r *Registry) BindDescriptors(descriptors map[string]types.TypeDescriptor) error {
	return r.BindDescriptorsAt(capability.V1, descriptors)
}

// BindDescriptorsAt 按语义级别安装类型图：v2 的描述可以引用内建类型 int、uint；v1 没有这两个
// 类型，引用它们仍报「未定义」（冻结）。
func (r *Registry) BindDescriptorsAt(level capability.Level, descriptors map[string]types.TypeDescriptor) error {
	if level != capability.V2 {
		for _, descriptor := range descriptors {
			for _, ref := range descriptorReferences(descriptor) {
				if _, defined := descriptors[ref]; !defined && isLevel2Primitive(ref) {
					return werr.Newf(werr.CodeSymbol, "type descriptor %q is not defined", ref)
				}
			}
		}
	}
	if len(descriptors) > maxDescriptorCount {
		return werr.Newf(werr.CodeBudget, "type descriptor count %d exceeds %d", len(descriptors), maxDescriptorCount)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	candidates := make(map[string]types.TypeDescriptor, len(descriptors))
	stagedNames := make(map[string]string, len(r.descriptorNameToID)+len(descriptors))
	for name, id := range r.descriptorNameToID {
		stagedNames[name] = id
	}
	fieldCount := 0
	for id, input := range descriptors {
		descriptor := cloneDescriptor(input)
		if descriptor.ID == "" {
			descriptor.ID = id
		}
		if descriptor.ID != id {
			return werr.Newf(werr.CodeASTShape, "type descriptor key %q does not match id %q", id, descriptor.ID)
		}
		if descriptor.LanguageName == "" {
			return werr.Newf(werr.CodeASTShape, "type descriptor %q has empty language_name", id)
		}
		if descriptor.Kind == types.TypeKindArray && descriptor.Length < 0 {
			return werr.Newf(werr.CodeASTShape, "array type descriptor %q has negative length %d", id, descriptor.Length)
		}
		if descriptor.Fingerprint != "" && descriptor.Fingerprint != types.DescriptorFingerprint(descriptor) {
			return werr.Newf(werr.CodeASTShape, "type descriptor %q fingerprint mismatch", id)
		}
		fieldCount += len(descriptor.Fields)
		if fieldCount > maxDescriptorFields {
			return werr.Newf(werr.CodeBudget, "type descriptor fields exceed %d", maxDescriptorFields)
		}
		if prior, ok := r.descriptors[id]; ok && types.DescriptorFingerprint(prior) != types.DescriptorFingerprint(descriptor) {
			return werr.Newf(werr.CodeASTShape, "type descriptor %q conflicts with existing definition", id)
		}
		descriptor.Fingerprint = types.DescriptorFingerprint(descriptor)
		candidates[id] = descriptor
	}
	// Each language name resolves to one descriptor. The only names several
	// descriptors share are array<T>: a slice and fixed-length arrays of one
	// element type are all WLang arrays. The name resolves to the slice, else
	// to the array with the smallest ID, independent of map order.
	ids := make([]string, 0, len(candidates))
	for id := range candidates {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		descriptor := candidates[id]
		priorID, ok := stagedNames[descriptor.LanguageName]
		if !ok || priorID == id {
			stagedNames[descriptor.LanguageName] = id
			continue
		}
		prior, ok := candidates[priorID]
		if !ok {
			prior = r.descriptors[priorID]
		}
		if !sameSequence(prior, descriptor) {
			return werr.Newf(werr.CodeASTShape, "language type %q maps to both %q and %q", descriptor.LanguageName, priorID, id)
		}
		if descriptor.Kind == types.TypeKindSlice {
			stagedNames[descriptor.LanguageName] = id
		}
	}
	for id := range candidates {
		if err := validateDescriptorGraph(id, candidates, nil, 0); err != nil {
			return err
		}
		if _, err := descriptorZeroCost(id, candidates, map[string]int64{}); err != nil {
			return err
		}
	}
	for id, descriptor := range candidates {
		r.descriptors[id] = descriptor
	}
	r.descriptorNameToID = stagedNames
	return nil
}

// sameSequence reports whether a and b are slices or arrays of one element
// type, which share the language name array<T>.
func sameSequence(a, b types.TypeDescriptor) bool {
	sequence := func(kind types.TypeKind) bool {
		return kind == types.TypeKindSlice || kind == types.TypeKindArray
	}
	return sequence(a.Kind) && sequence(b.Kind) && a.Elem == b.Elem
}

func descriptorZeroCost(id string, descriptors map[string]types.TypeDescriptor, memo map[string]int64) (int64, error) {
	if isBuiltinTypeID(id) {
		return 1, nil
	}
	if cost, ok := memo[id]; ok {
		return cost, nil
	}
	descriptor := descriptors[id]
	cost := int64(1)
	switch descriptor.Kind {
	case types.TypeKindAlias:
		underlyingCost, err := descriptorZeroCost(descriptor.Underlying, descriptors, memo)
		if err != nil {
			return 0, err
		}
		cost = underlyingCost
	case types.TypeKindRecord:
		for _, field := range descriptor.Fields {
			fieldCost, err := descriptorZeroCost(field.TypeID, descriptors, memo)
			if err != nil {
				return 0, err
			}
			if fieldCost > maxDescriptorZeroValues-cost {
				return 0, descriptorZeroBudgetError(id)
			}
			cost += fieldCost
		}
	case types.TypeKindArray:
		elemCost, err := descriptorZeroCost(descriptor.Elem, descriptors, memo)
		if err != nil {
			return 0, err
		}
		if descriptor.Length > 0 && elemCost > (maxDescriptorZeroValues-1)/descriptor.Length {
			return 0, descriptorZeroBudgetError(id)
		}
		cost += descriptor.Length * elemCost
	case types.TypeKindPointer, types.TypeKindSlice, types.TypeKindMap:
		// Their zero carriers are nil and do not expand their element graphs.
	default:
		return 0, werr.Newf(werr.CodeASTShape, "type descriptor %q has unsupported kind %q", id, descriptor.Kind)
	}
	if cost > maxDescriptorZeroValues {
		return 0, descriptorZeroBudgetError(id)
	}
	memo[id] = cost
	return cost, nil
}

func descriptorZeroBudgetError(id string) error {
	return werr.Newf(werr.CodeBudget,
		"type descriptor %q zero value exceeds %d expanded values", id, maxDescriptorZeroValues)
}

// validateDescriptorGraph checks that every type id reaches is defined and
// that no type contains itself directly. A pointer, slice or map breaks a
// cycle: its zero value is nil, so recursive types such as
// type Node struct{ Children []*Node } are valid, exactly as in Go. Only the
// chains of direct containment (record fields, array elements, alias
// underlying types) are followed, and their depth is bounded.
func validateDescriptorGraph(id string, descriptors map[string]types.TypeDescriptor, stack map[string]bool, depth int) error {
	if isBuiltinTypeID(id) {
		return nil
	}
	if depth > maxDescriptorDepth {
		return werr.Newf(werr.CodeBudget, "type descriptor graph exceeds depth %d at %q", maxDescriptorDepth, id)
	}
	descriptor, ok := descriptors[id]
	if !ok {
		return werr.Newf(werr.CodeSymbol, "type descriptor %q is not defined", id)
	}
	if stack == nil {
		stack = map[string]bool{}
	}
	if stack[id] {
		return werr.Newf(werr.CodeType, "type descriptor %q contains itself without a pointer, slice or map", id)
	}
	stack[id] = true
	defer delete(stack, id)
	indirect := descriptor.Kind == types.TypeKindPointer || descriptor.Kind == types.TypeKindSlice || descriptor.Kind == types.TypeKindMap
	for _, ref := range descriptorReferences(descriptor) {
		if indirect {
			if _, ok := descriptors[ref]; !ok && !isBuiltinTypeID(ref) {
				return werr.Newf(werr.CodeSymbol, "type descriptor %q is not defined", ref)
			}
			continue
		}
		if err := validateDescriptorGraph(ref, descriptors, stack, depth+1); err != nil {
			return err
		}
	}
	return nil
}

func descriptorReferences(descriptor types.TypeDescriptor) []string {
	switch descriptor.Kind {
	case types.TypeKindAlias:
		return []string{descriptor.Underlying}
	case types.TypeKindPointer, types.TypeKindSlice, types.TypeKindArray:
		return []string{descriptor.Elem}
	case types.TypeKindMap:
		return []string{descriptor.Key, descriptor.Elem}
	case types.TypeKindRecord:
		refs := make([]string, len(descriptor.Fields))
		for i, field := range descriptor.Fields {
			refs[i] = field.TypeID
		}
		return refs
	default:
		return nil
	}
}

// isBuiltinTypeIDAt 在 v1 下不把 int、uint 当作内建类型（v1 没有这两个类型）。
func isBuiltinTypeIDAt(level capability.Level, id string) bool {
	return isBuiltinTypeID(id) && (level == capability.V2 || !isLevel2Primitive(id))
}

func isBuiltinTypeID(id string) bool {
	switch id {
	case types.TString, types.TBoolean,
		types.TInt8, types.TInt16, types.TInt32, types.TInt64,
		types.TUint8, types.TUint16, types.TUint32, types.TUint64,
		types.TInt, types.TUint,
		types.TFloat32, types.TFloat64, types.TAny, types.TError, types.TNull:
		return true
	}
	return false
}

// Descriptor resolves either a canonical descriptor ID or a language name.
func (r *Registry) Descriptor(name string) (types.TypeDescriptor, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	id := name
	if mapped, ok := r.descriptorNameToID[name]; ok {
		id = mapped
	}
	descriptor, ok := r.descriptors[id]
	return cloneDescriptor(descriptor), ok
}

func cloneDescriptor(descriptor types.TypeDescriptor) types.TypeDescriptor {
	descriptor.Fields = append([]types.FieldDescriptor(nil), descriptor.Fields...)
	return descriptor
}

type underlyingKey struct {
	level capability.Level
	name  string
}

// UnderlyingAt 返回具名类型 typeName（语言类型名或 descriptor ID）的底层类型的语言类型名：
// 沿 alias descriptor 一路展开到第一个非 alias 的类型，基础类型返回基础类型名（"string"、"int"），
// slice 与 map 返回 "array<T>"、"map<K,V>"。typeName 不是 alias descriptor 时返回 false。
// v1 没有 int、uint 类型，level 决定它们是不是内建类型。
func (r *Registry) UnderlyingAt(level capability.Level, typeName string) (string, bool) {
	key := underlyingKey{level, typeName}
	if cached, ok := r.underlyingCache.Load(key); ok {
		return cached.(string), true
	}
	descriptor, ok := r.Descriptor(typeName)
	if !ok || descriptor.Kind != types.TypeKindAlias {
		return "", false
	}
	id := descriptor.Underlying
	for depth := 0; depth <= maxDescriptorDepth; depth++ {
		if isBuiltinTypeIDAt(level, id) {
			r.underlyingCache.Store(key, id)
			return id, true
		}
		next, ok := r.collectionDescriptor(level, id)
		if !ok {
			return "", false
		}
		if next.Kind != types.TypeKindAlias {
			r.underlyingCache.Store(key, next.LanguageName)
			return next.LanguageName, true
		}
		id = next.Underlying
	}
	return "", false
}

// DescriptorID resolves a language name to its canonical ID.
func (r *Registry) DescriptorID(name string) (string, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	if _, ok := r.descriptors[name]; ok {
		return name, true
	}
	id, ok := r.descriptorNameToID[name]
	return id, ok
}

// boundFunc captures a host function via reflect.
type boundFunc struct {
	registry *Registry
	name     string
	impl     reflect.Value
	inTypes  []reflect.Type
	outTypes []reflect.Type
	wantsCtx bool
	wantsEnv bool
	// implV2 非零时，v2 程序调用它而不是 impl（见 FuncSpec.ImplV2）。
	implV2     reflect.Value
	variadic   bool
	pure       bool
	capability []string
	deprecated string
	guard      func(types.Limits, []any) error
}

type boundPackage struct {
	name  string
	funcs map[string]*boundFunc
}

type boundType struct {
	name      string
	rt        reflect.Type
	methods   map[string]*boundFunc
	overloads map[string]*overloadSet
	// excluded records exported method names that were filtered out by
	// BindOptions Include/Exclude. Dispatch consults this set to surface a
	// targeted E_SYMBOL instead of E_OPERATOR_NOT_FOUND (TC-361).
	excluded map[string]bool
}

// GoMethodOverload names one Go method participating in an overload set.
type GoMethodOverload struct {
	GoMethod string
}

// BindMethodOverloads maps an operator to multiple Go methods on a type
// (§2.5 overload table).
func (r *Registry) BindMethodOverloads(typeName, operator string,
	overloads []GoMethodOverload) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	bt := r.types[typeName]
	if bt == nil {
		return werr.Newf(werr.CodeSymbol, "type %q has no bound methods", typeName)
	}
	set := &overloadSet{name: operator}
	for _, ov := range overloads {
		fn, ok := bt.methods[ov.GoMethod]
		if !ok {
			return werr.Newf(werr.CodeSymbol,
				"method %q not bound on %q", ov.GoMethod, typeName)
		}
		set.cands = append(set.cands, fn)
	}
	if bt.overloads == nil {
		bt.overloads = map[string]*overloadSet{}
	}
	bt.overloads[operator] = set
	return nil
}

// overloadSet groups candidate functions for an operator.
type overloadSet struct {
	name  string
	cands []*boundFunc
}

// pickOverload selects the best candidate by the §2.5 priority table.
// Returns E_AMBIGUOUS_OVERLOAD when two candidates tie at the top score.
func pickOverload(set *overloadSet, args []types.Value) (*boundFunc, *werr.LangError) {
	type scored struct {
		fn    *boundFunc
		score int
	}
	var best []scored
	bestScore := -1
	for _, c := range set.cands {
		s, ok := scoreCandidate(c, args)
		if !ok {
			continue
		}
		if s > bestScore {
			bestScore = s
			best = []scored{{c, s}}
		} else if s == bestScore {
			best = append(best, scored{c, s})
		}
	}
	if len(best) == 0 {
		return nil, werr.Newf(werr.CodeOperatorNotFound,
			"no matching overload for %q", set.name)
	}
	if len(best) > 1 {
		return nil, werr.Newf(werr.CodeAmbiguousOverload,
			"ambiguous overload for %q (%d candidates at score %d)",
			set.name, len(best), bestScore)
	}
	return best[0].fn, nil
}

// scoreCandidate returns the worst-case score of matching args to candidate
// signature, or (0, false) when unfit.
func scoreCandidate(bf *boundFunc, args []types.Value) (int, bool) {
	expected := len(bf.inTypes)
	if bf.variadic {
		if len(args) < expected-1 {
			return 0, false
		}
	} else if len(args) != expected {
		return 0, false
	}
	worst := 100
	for i, a := range args {
		var tgt reflect.Type
		if bf.variadic && i >= expected-1 {
			tgt = bf.inTypes[expected-1].Elem()
		} else {
			tgt = bf.inTypes[i]
		}
		s, ok := matchScore(a, tgt)
		if !ok {
			return 0, false
		}
		if s < worst {
			worst = s
		}
	}
	return worst, true
}

// matchScore returns the match priority between an arg and a target Go type.
// 100 exact, 80 numeric promotion, 60 precision promotion, 40 convertible, 10 any.
func matchScore(a types.Value, tgt reflect.Type) (int, bool) {
	if _, ok := a.Go().(*types.OutArg); ok && a.TypeName() == types.TOut {
		if tgt.Kind() == reflect.Pointer || tgt.Kind() == reflect.Interface {
			return 80, true
		}
		return 0, false
	}
	// any target: priority 10.
	if tgt.Kind() == reflect.Interface && tgt.NumMethod() == 0 {
		return 10, true
	}
	gv := reflect.ValueOf(a.Go())
	if !gv.IsValid() {
		// null only fits pointer/interface/slice/map as zero value.
		switch tgt.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
			return 60, true
		}
		return 0, false
	}
	gt := gv.Type()
	if gt == tgt {
		return 100, true
	}
	// Numeric widening
	if isIntKind(gt.Kind()) && isIntKind(tgt.Kind()) && tgt.Size() >= gt.Size() &&
		sameSignedness(gt.Kind(), tgt.Kind()) {
		return 80, true
	}
	if isFloatKind(gt.Kind()) && isFloatKind(tgt.Kind()) && tgt.Size() >= gt.Size() {
		return 80, true
	}
	// int -> float widening
	if isIntKind(gt.Kind()) && isFloatKind(tgt.Kind()) {
		return 60, true
	}
	// Assignable/convertible
	if gt.AssignableTo(tgt) {
		return 100, true
	}
	if gt.ConvertibleTo(tgt) {
		return 40, true
	}
	// Constructor coercion: arg is string and target has a registered literal
	// constructor producing the target type (TC-648).
	if gt.Kind() == reflect.String {
		if _, ok := types.LookupConstructorForGoType(tgt); ok {
			return 30, true
		}
	}
	return 0, false
}

func isIntKind(k reflect.Kind) bool {
	switch k {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return true
	}
	return false
}

func isFloatKind(k reflect.Kind) bool {
	return k == reflect.Float32 || reflect.Float64 == k
}

func sameSignedness(a, b reflect.Kind) bool {
	isSigned := func(k reflect.Kind) bool {
		switch k {
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			return true
		}
		return false
	}
	return isSigned(a) == isSigned(b)
}

// PackageNames returns the set of package names as a map (string -> any marker).
// Used by the runtime to resolve {"pkg":"..."} references.
func (r *Registry) PackageNames() map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make(map[string]any, len(r.packages))
	for k := range r.packages {
		out[k] = struct{}{}
	}
	return out
}

// BindSymbol registers a static Go symbol value such as "pkg.Func".
func (r *Registry) BindSymbol(name string, value any) error {
	if name == "" {
		return werr.New(werr.CodeASTShape, "BindSymbol: empty name")
	}
	v, err := symbolValue(capability.V1, r, name, value)
	if err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.symbols[name]; ok {
		return werr.Newf(werr.CodeASTShape, "symbol %q already registered", name)
	}
	r.symbols[name] = v
	r.symbolSources[name] = value
	return nil
}

// ResolveSymbol returns the value bound to a static symbol under wflang/v1.
func (r *Registry) ResolveSymbol(name, path string) (types.Value, error) {
	return r.ResolveSymbolAt(capability.V1, name, path)
}

// ResolveSymbolAt 按语义级别返回静态符号的值：v2 下 Go 的 int、uint 是独立的 int、uint
// 类型，函数值的类型名同样按 v2 映射。
func (r *Registry) ResolveSymbolAt(level capability.Level, name, path string) (types.Value, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	v, ok := r.symbols[name]
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeSymbol,
			"symbol %q not found", name).WithPath(path)
	}
	if level == capability.V2 {
		if source := r.symbolSources[name]; source != nil {
			if _, isValue := source.(types.Value); !isValue {
				return symbolValue(level, r, name, source)
			}
		}
	}
	return v, nil
}

// ZeroValue returns the typed Go zero value for a primitive or registered type.
// 它是 wflang/v1 的零值，等于 ZeroValueAt(capability.V1, ...)。
func (r *Registry) ZeroValue(typeName, path string) (types.Value, error) {
	return r.ZeroValueAt(capability.V1, typeName, path)
}

// ZeroValueAt 按语义级别返回零值。v2 下指向基础类型的指针（*int64）的零值是 nil 指针，
// map 的值类型可以是指向基础类型的指针（map<string,*int64>）；v1 对这两者报错（冻结）。
func (r *Registry) ZeroValueAt(level capability.Level, typeName, path string) (types.Value, error) {
	if level == capability.V2 && strings.HasPrefix(typeName, "*") {
		if _, err := primitiveReflectType(typeName[1:]); err == nil && typeName[1:] != types.TAny {
			return types.NewValue(typeName, nil), nil
		}
	}
	if v, ok := primitiveZero(typeName); ok && (level == capability.V2 || !isLevel2Primitive(typeName)) {
		return v, nil
	}
	if descriptor, ok := r.Descriptor(typeName); ok {
		return r.zeroDescriptor(level, descriptor, path, map[string]bool{})
	}
	if strings.HasPrefix(typeName, "array<") && strings.HasSuffix(typeName, ">") {
		return types.NewNilArrayAt(level, typeName[6:len(typeName)-1]), nil
	}
	if types.IsFuncType(typeName) {
		// The zero value of a function type is a nil function (Go `var f func(int) int`).
		return types.NewValue(typeName, nil), nil
	}
	if k, v, ok := splitMapTypeName(typeName); ok {
		kt, err := primitiveReflectTypeAt(level, k)
		if err != nil {
			return types.Value{}, werr.Newf(werr.CodeType,
				"%s: bad key type: %v", typeName, err).WithPath(path)
		}
		vt, err := primitiveReflectTypeAt(level, v)
		if level == capability.V2 && err != nil && strings.HasPrefix(v, "*") && v[1:] != types.TAny {
			if elem, elemErr := primitiveReflectTypeAt(level, v[1:]); elemErr == nil {
				vt, err = reflect.PointerTo(elem), nil
			}
		}
		if err != nil {
			return types.Value{}, werr.Newf(werr.CodeType,
				"%s: bad value type: %v", typeName, err).WithPath(path)
		}
		if !validMapKeyReflectType(kt) {
			return types.Value{}, werr.Newf(werr.CodeType,
				"%s: key type %s is not comparable", typeName, k).WithPath(path)
		}
		return types.NewValue(typeName, reflect.Zero(reflect.MapOf(kt, vt)).Interface()), nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	bt, ok := r.types[typeName]
	if !ok || bt.rt == nil {
		return types.Value{}, werr.Newf(werr.CodeSymbol,
			"type %q not registered", typeName).WithPath(path)
	}
	return types.NewValue(typeName, reflect.Zero(bt.rt).Interface()), nil
}

func (r *Registry) zeroDescriptor(level capability.Level, descriptor types.TypeDescriptor, path string, stack map[string]bool) (types.Value, error) {
	if stack[descriptor.ID] {
		return types.Value{}, werr.Newf(werr.CodeType, "recursive type descriptor %q", descriptor.ID).WithPath(path)
	}
	next := make(map[string]bool, len(stack)+1)
	for id, present := range stack {
		next[id] = present
	}
	next[descriptor.ID] = true
	switch descriptor.Kind {
	case types.TypeKindAlias:
		value, err := r.zeroByID(level, descriptor.Underlying, path, next)
		if err != nil {
			return types.Value{}, err
		}
		return types.NewValue(descriptor.LanguageName, value.Go()), nil
	case types.TypeKindRecord:
		fields := make(map[string]types.Value, len(descriptor.Fields))
		aliases := make(map[string]string, len(descriptor.Fields))
		for _, field := range descriptor.Fields {
			value, err := r.zeroByID(level, field.TypeID, path+"/"+field.GoName, next)
			if err != nil {
				return types.Value{}, err
			}
			fields[field.GoName] = value
			if field.JSONName != "" && field.JSONName != field.GoName {
				aliases[field.JSONName] = field.GoName
			}
		}
		return types.NewRecordWithAliases(descriptor.LanguageName, fields, aliases), nil
	case types.TypeKindPointer:
		return types.NewValue(descriptor.LanguageName, nil), nil
	case types.TypeKindSlice:
		name := descriptor.LanguageName
		if strings.HasPrefix(name, "array<") && strings.HasSuffix(name, ">") {
			return types.NewNilArrayAt(level, name[6:len(name)-1]), nil
		}
		return types.NewValue(name, []any(nil)), nil
	case types.TypeKindArray:
		items := make([]any, descriptor.Length)
		for i := range items {
			value, err := r.zeroByID(level, descriptor.Elem, path, next)
			if err != nil {
				return types.Value{}, err
			}
			items[i] = value.Go()
		}
		return types.NewValue(descriptor.LanguageName, items), nil
	case types.TypeKindMap:
		return types.NewValue(descriptor.LanguageName, map[string]any(nil)), nil
	default:
		return types.Value{}, werr.Newf(werr.CodeType, "type descriptor %q has unsupported kind %q", descriptor.ID, descriptor.Kind).WithPath(path)
	}
}

func (r *Registry) zeroByID(level capability.Level, id, path string, stack map[string]bool) (types.Value, error) {
	// int、uint 是 v2 才有的内建类型：同一个 Registry 先绑过 v2 的类型图时，v1 的零值不出现它们。
	if value, ok := primitiveZero(id); ok && (level == capability.V2 || !isLevel2Primitive(id)) {
		return value, nil
	}
	descriptor, ok := r.Descriptor(id)
	if !ok {
		return types.Value{}, werr.Newf(werr.CodeSymbol, "type descriptor %q is not defined", id).WithPath(path)
	}
	return r.zeroDescriptor(level, descriptor, path, stack)
}

func splitMapTypeName(typeName string) (string, string, bool) {
	const prefix = "map<"
	if len(typeName) < len(prefix)+3 || !strings.HasPrefix(typeName, prefix) || !strings.HasSuffix(typeName, ">") {
		return "", "", false
	}
	body := typeName[len(prefix) : len(typeName)-1]
	parts := strings.SplitN(body, ",", 2)
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", "", false
	}
	return parts[0], parts[1], true
}

// isLevel2Primitive 报告类型名是不是 v2 才有的基础类型（int、uint）。v1 没有这两个类型，
// 按 v1 的零值与类型映射它们仍是未知类型名。
func isLevel2Primitive(typeName string) bool {
	return typeName == types.TInt || typeName == types.TUint
}

// primitiveReflectTypeAt 在 v1 下把 int、uint 当作未知类型名（与引入 v2 之前相同）。
func primitiveReflectTypeAt(level capability.Level, typeName string) (reflect.Type, error) {
	if level != capability.V2 && isLevel2Primitive(typeName) {
		return nil, werr.Newf(werr.CodeType, "unsupported type %q", typeName)
	}
	return primitiveReflectType(typeName)
}

func primitiveReflectType(typeName string) (reflect.Type, error) {
	switch typeName {
	case types.TString:
		return reflect.TypeOf(""), nil
	case types.TBoolean:
		return reflect.TypeOf(false), nil
	case types.TInt8:
		return reflect.TypeOf(int8(0)), nil
	case types.TInt16:
		return reflect.TypeOf(int16(0)), nil
	case types.TInt32:
		return reflect.TypeOf(int32(0)), nil
	case types.TInt64:
		return reflect.TypeOf(int64(0)), nil
	case types.TInt:
		return reflect.TypeOf(int(0)), nil
	case types.TUint:
		return reflect.TypeOf(uint(0)), nil
	case types.TUint8:
		return reflect.TypeOf(uint8(0)), nil
	case types.TUint16:
		return reflect.TypeOf(uint16(0)), nil
	case types.TUint32:
		return reflect.TypeOf(uint32(0)), nil
	case types.TUint64:
		return reflect.TypeOf(uint64(0)), nil
	case types.TFloat32:
		return reflect.TypeOf(float32(0)), nil
	case types.TFloat64:
		return reflect.TypeOf(float64(0)), nil
	case types.TAny, "":
		var anyT any
		return reflect.TypeOf(&anyT).Elem(), nil
	}
	return nil, werr.Newf(werr.CodeType, "unsupported type %q", typeName)
}

func validMapKeyReflectType(rt reflect.Type) bool {
	return rt != nil && rt.Comparable()
}

// CallValue invokes a Go function carrier through the same reflection path as
// host package and method calls.
func (r *Registry) CallValue(ctx context.Context, fn types.Value,
	args []types.Value, path string) (types.Value, error) {
	return r.CallValueAt(ctx, capability.V1, fn, args, path)
}

// CallValueAt 与 CallValue 相同，宿主函数的参数与结果按 level 映射（v2 的 int 是独立类型）。
func (r *Registry) CallValueAt(ctx context.Context, level capability.Level, fn types.Value,
	args []types.Value, path string) (types.Value, error) {
	g := fn.Go()
	if g == nil {
		return types.Value{}, werr.Newf(werr.CodeType,
			"call.fn must be Go function, got %s", fn.TypeName()).WithPath(path)
	}
	rv := reflect.ValueOf(g)
	if !rv.IsValid() || rv.Kind() != reflect.Func {
		return types.Value{}, werr.Newf(werr.CodeType,
			"call.fn must be Go function, got %s", fn.TypeName()).WithPath(path)
	}
	bf, err := bindOne(fn.TypeName(), g, false, nil)
	if err != nil {
		return types.Value{}, err
	}
	bf.registry = r
	return bf.call(ctx, level, nil, args, path)
}

// BindMethodValue returns a receiver-bound Go function value for
// {"method":[receiver,"Name"]}. Registered receiver types honor Include,
// Exclude, and capability rules before the method value is created.
func (r *Registry) BindMethodValue(ctx context.Context, recv types.Value, name, path string) (types.Value, error) {
	return r.BindMethodValueAt(ctx, capability.V1, recv, name, path)
}

// BindMethodValueAt 与 BindMethodValue 相同，方法值的类型名按 level 映射。
func (r *Registry) BindMethodValueAt(ctx context.Context, level capability.Level, recv types.Value, name, path string) (types.Value, error) {
	if recv.IsNull() || recv.Go() == nil {
		return types.Value{}, werr.Newf(werr.CodeNilReceiver,
			"receiver is null for method value %q", name).WithPath(path)
	}

	r.mu.RLock()
	bt, ok := r.lookupBoundTypeForReceiver(recv)
	if !ok {
		r.mu.RUnlock()
		return reflectMethodValue(level, r, recv, name, path)
	}
	fn, found := bt.methods[name]
	excluded := bt.excluded[name]
	r.mu.RUnlock()

	if !found {
		if excluded {
			return types.Value{}, werr.Newf(werr.CodeSymbol,
				"method %q is not bound on %s (excluded by BindOptions)",
				name, recv.TypeName()).WithPath(path)
		}
		return types.Value{}, werr.Newf(werr.CodeSymbol,
			"method %q not found on %s", name, recv.TypeName()).WithPath(path)
	}
	if err := checkCaps(ctx, fn.name, fn.capability, path); err != nil {
		return types.Value{}, err
	}
	return makeBoundMethodValue(ctx, level, recv, fn, path)
}

func (r *Registry) lookupBoundTypeForReceiver(recv types.Value) (*boundType, bool) {
	seen := map[string]bool{}
	names := []string{recv.TypeName()}
	if g := recv.Go(); g != nil {
		rt := reflect.TypeOf(g)
		names = append(names, types.AutoHostTypeName(rt))
		if rt.Kind() == reflect.Pointer {
			names = append(names, types.AutoHostTypeName(rt.Elem()))
		} else {
			names = append(names, types.AutoHostTypeName(reflect.PointerTo(rt)))
		}
	}
	for _, name := range names {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		if bt, ok := r.types[name]; ok {
			return bt, true
		}
	}
	return nil, false
}

func makeBoundMethodValue(ctx context.Context, level capability.Level, recv types.Value, fn *boundFunc, path string) (types.Value, error) {
	if fn.impl.Type().NumIn() == 0 {
		return types.Value{}, werr.Newf(werr.CodeType,
			"method %q has no receiver parameter", fn.name).WithPath(path)
	}
	receiver, err := bindReceiverValue(recv, fn.impl.Type().In(0))
	if err != nil {
		return types.Value{}, err.WithPath(path)
	}
	inTypes := append([]reflect.Type(nil), fn.inTypes...)
	outTypes := append([]reflect.Type(nil), fn.outTypes...)
	ft := reflect.FuncOf(inTypes, outTypes, fn.variadic)
	wrapper := reflect.MakeFunc(ft, func(args []reflect.Value) []reflect.Value {
		in := []reflect.Value{receiver}
		if fn.wantsCtx {
			in = append(in, reflect.ValueOf(ctx))
		}
		if fn.wantsEnv {
			in = append(in, reflect.ValueOf(Env{Caps: capsFromCtx(ctx), Path: path}))
		}
		in = append(in, args...)
		if fn.variadic && len(in) == fn.impl.Type().NumIn() &&
			in[len(in)-1].Type().AssignableTo(fn.impl.Type().In(fn.impl.Type().NumIn()-1)) {
			return fn.impl.CallSlice(in)
		}
		return fn.impl.Call(in)
	})
	return types.NewValue(funcTypeName(level, fn), wrapper.Interface()), nil
}

func bindReceiverValue(recv types.Value, target reflect.Type) (reflect.Value, *werr.LangError) {
	if recv.Go() == nil {
		return reflect.Value{}, werr.Newf(werr.CodeNilReceiver,
			"receiver is null for method value %q", recv.TypeName())
	}
	rv := reflect.ValueOf(recv.Go())
	if !rv.IsValid() {
		return reflect.Value{}, werr.Newf(werr.CodeNilReceiver,
			"receiver is null for method value %q", recv.TypeName())
	}
	if rv.Type().AssignableTo(target) {
		return rv, nil
	}
	if rv.Type().ConvertibleTo(target) {
		return rv.Convert(target), nil
	}
	if target.Kind() == reflect.Pointer {
		elem := target.Elem()
		if rv.Type().AssignableTo(elem) {
			ptr := reflect.New(elem)
			ptr.Elem().Set(rv)
			return ptr, nil
		}
		if rv.Type().ConvertibleTo(elem) {
			ptr := reflect.New(elem)
			ptr.Elem().Set(rv.Convert(elem))
			return ptr, nil
		}
	}
	if rv.Kind() == reflect.Pointer && !rv.IsNil() {
		elem := rv.Elem()
		if elem.Type().AssignableTo(target) {
			return elem, nil
		}
		if elem.Type().ConvertibleTo(target) {
			return elem.Convert(target), nil
		}
	}
	return reflect.Value{}, werr.Newf(werr.CodeType,
		"receiver %s cannot bind method receiver %s", recv.TypeName(), target)
}

func reflectMethodValue(level capability.Level, r *Registry, recv types.Value, name, path string) (types.Value, error) {
	if recv.IsNull() || recv.Go() == nil {
		return types.Value{}, werr.Newf(werr.CodeNilReceiver,
			"receiver is null for method value %q", name).WithPath(path)
	}
	rv := reflect.ValueOf(recv.Go())
	if !rv.IsValid() {
		return types.Value{}, werr.Newf(werr.CodeNilReceiver,
			"receiver is null for method value %q", name).WithPath(path)
	}
	mv := rv.MethodByName(name)
	if !mv.IsValid() && rv.Kind() != reflect.Pointer {
		ptr := reflect.New(rv.Type())
		ptr.Elem().Set(rv)
		mv = ptr.MethodByName(name)
	}
	if !mv.IsValid() {
		return types.Value{}, werr.Newf(werr.CodeSymbol,
			"method %q not found on %s", name, recv.TypeName()).WithPath(path)
	}
	bf, err := bindOne(name, mv.Interface(), false, nil)
	if err != nil {
		return types.Value{}, err
	}
	bf.registry = r
	return types.NewValue(funcTypeName(level, bf), mv.Interface()), nil
}

func symbolValue(level capability.Level, r *Registry, name string, value any) (types.Value, error) {
	if v, ok := value.(types.Value); ok {
		return v, nil
	}
	if value == nil {
		v, _ := types.NewNull()
		return v, nil
	}
	rv := reflect.ValueOf(value)
	if rv.IsValid() && rv.Kind() == reflect.Func {
		bf, err := bindOne(name, value, false, nil)
		if err != nil {
			return types.Value{}, err
		}
		bf.registry = r
		return types.NewValue(funcTypeName(level, bf), value), nil
	}
	return wrapResultAt(level, rv), nil
}

func funcTypeName(level capability.Level, bf *boundFunc) string {
	params := make([]string, 0, len(bf.inTypes))
	returns := make([]string, 0, len(bf.outTypes))
	for _, t := range bf.inTypes {
		params = append(params, reflectToTypeNameAt(level, t))
	}
	for _, t := range bf.outTypes {
		returns = append(returns, reflectToTypeNameAt(level, t))
	}
	return types.FuncType(params, returns)
}

func primitiveZero(typeName string) (types.Value, bool) {
	switch typeName {
	case types.TString:
		return types.NewValue(types.TString, ""), true
	case types.TBoolean:
		return types.NewValue(types.TBoolean, false), true
	case types.TInt8:
		return types.NewValue(types.TInt8, int8(0)), true
	case types.TInt16:
		return types.NewValue(types.TInt16, int16(0)), true
	case types.TInt32:
		return types.NewValue(types.TInt32, int32(0)), true
	case types.TInt64:
		return types.NewValue(types.TInt64, int64(0)), true
	case types.TInt:
		return types.NewValue(types.TInt, int(0)), true
	case types.TUint:
		return types.NewValue(types.TUint, uint(0)), true
	case types.TUint8:
		return types.NewValue(types.TUint8, uint8(0)), true
	case types.TUint16:
		return types.NewValue(types.TUint16, uint16(0)), true
	case types.TUint32:
		return types.NewValue(types.TUint32, uint32(0)), true
	case types.TUint64:
		return types.NewValue(types.TUint64, uint64(0)), true
	case types.TFloat32:
		return types.NewValue(types.TFloat32, float32(0)), true
	case types.TFloat64:
		return types.NewValue(types.TFloat64, float64(0)), true
	case types.TNull, types.TAny:
		// The zero value of any is nil.
		v, _ := types.NewNull()
		return v, true
	}
	return types.Value{}, false
}

// HasOverloads reports whether op has more than one candidate registered
// (across all bound types and packages). Used by the compile-time type
// checker to flag any-typed arguments in overloaded calls (TC-653).
func (r *Registry) HasOverloads(op string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	count := 0
	for _, pkg := range r.packages {
		if _, ok := pkg.funcs[op]; ok {
			count++
			if count > 1 {
				return true
			}
		}
	}
	for _, bt := range r.types {
		if set, ok := bt.overloads[op]; ok && len(set.cands) > 1 {
			return true
		}
		if _, ok := bt.methods[op]; ok {
			count++
			if count > 1 {
				return true
			}
		}
	}
	return false
}

// HasOperator reports whether op is registered anywhere in this Registry.
// It returns true if op matches a function in any package, a method on any
// bound type, or an overload entry. Used by the builder to validate symbols
// before they reach CompileJSON (LANGUAGE.md §5.6 / TC-464).
func (r *Registry) HasOperator(op string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, pkg := range r.packages {
		if _, ok := pkg.funcs[op]; ok {
			return true
		}
	}
	for _, bt := range r.types {
		if _, ok := bt.methods[op]; ok {
			return true
		}
		if _, ok := bt.overloads[op]; ok {
			return true
		}
	}
	return false
}

// HasPackageFunc reports whether package pkg defines function op.
func (r *Registry) HasPackageFunc(pkg, op string) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bp, ok := r.packages[pkg]
	if !ok {
		return false
	}
	_, ok = bp.funcs[op]
	return ok
}

// BindGoPackage registers a package with a spec.
func (r *Registry) BindGoPackage(name string, spec PackageSpec) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.packages[name]; ok {
		return werr.Newf(werr.CodeASTShape, "package %q already registered", name)
	}
	pkg := &boundPackage{name: name, funcs: map[string]*boundFunc{}}
	for _, fs := range spec.Functions {
		bf, err := bindOne(fs.GoName, fs.Impl, fs.Pure, fs.Capabilities)
		if err != nil {
			return err
		}
		bf.registry = r
		bf.deprecated = fs.Deprecated
		bf.guard = fs.Guard
		if fs.ImplV2 != nil {
			if reflect.TypeOf(fs.ImplV2) != reflect.TypeOf(fs.Impl) {
				return werr.Newf(werr.CodeASTShape, "ImplV2 of %q must have the signature of Impl", fs.GoName)
			}
			bf.implV2 = reflect.ValueOf(fs.ImplV2)
		}
		pkg.funcs[fs.GoName] = bf
	}
	r.packages[name] = pkg
	return nil
}

// BindGoPackageAuto reflects over a Go struct and binds its exported methods.
func (r *Registry) BindGoPackageAuto(name string, target any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, ok := r.packages[name]; ok {
		return werr.Newf(werr.CodeASTShape, "package %q already registered", name)
	}
	pkg := &boundPackage{name: name, funcs: map[string]*boundFunc{}}
	rv := reflect.ValueOf(target)
	rt := rv.Type()
	for i := 0; i < rv.NumMethod(); i++ {
		m := rt.Method(i)
		if !m.IsExported() {
			continue
		}
		impl := rv.Method(i)
		bf, err := bindOne(m.Name, impl.Interface(), false, nil)
		if err != nil {
			return err
		}
		bf.registry = r
		pkg.funcs[m.Name] = bf
	}
	r.packages[name] = pkg
	return nil
}

// StructType returns the reflect.Type of a registered struct (struct literal
// support, LANGUAGE.md §3.9). Only types whose underlying kind is reflect.Struct
// are reported. The returned type is the value type (no pointer indirection).
func (r *Registry) StructType(name string) (reflect.Type, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bt, ok := r.types[name]
	if !ok || bt.rt == nil {
		return nil, false
	}
	rt := bt.rt
	for rt.Kind() == reflect.Pointer {
		rt = rt.Elem()
	}
	if rt.Kind() != reflect.Struct {
		return nil, false
	}
	return rt, true
}

// AutoBindType registers a Go type's exported methods as callable on values of that type.
func (r *Registry) AutoBindType(v any) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	rt := reflect.TypeOf(v)
	// Store methods keyed by the type's AutoHostTypeName.
	name := types.AutoHostTypeName(rt)
	bt := r.types[name]
	if bt == nil {
		bt = &boundType{name: name, rt: rt, methods: map[string]*boundFunc{}}
		r.types[name] = bt
	} else if bt.rt == nil {
		bt.rt = rt
	}
	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if !m.IsExported() {
			continue
		}
		bf, err := bindMethod(m)
		if err != nil {
			return err
		}
		bf.registry = r
		bt.methods[m.Name] = bf
	}
	return nil
}

// BindOptions is the public knob set for BindType (LANGUAGE.md §4.5).
type BindOptions struct {
	// Constructor decodes a typed-literal raw string into the bound Go type.
	// Must be a func(string) (T, error) where T matches the Go type. Optional;
	// only required when the type appears in JSON typed literals (TC-360).
	Constructor any
	// Include filters method binding to this whitelist (TC-361).
	Include []string
	// Exclude filters method binding by name (TC-361). When both are set,
	// Include applies first, then Exclude.
	Exclude []string
	// Capabilities is the type-level required-capability set; merged into
	// each bound method's capability list (TC-363).
	Capabilities []string
	// Deprecated marks every bound method as deprecated with this guidance.
	Deprecated string
	// MethodOverrides allows fine-grained per-method overrides.
	MethodOverrides map[string]MethodOptions
}

// MethodOptions specifies per-method overrides for BindType.
type MethodOptions struct {
	Capabilities []string
	Deprecated   string
}

// BindType is the named-binding API specified in LANGUAGE.md §4.5: binds a Go
// type under both its short language-level name and its auto host-type name,
// optionally registering a typed-literal Constructor and applying include/
// exclude filters and metadata. Unlike AutoBindType, BindType collects all
// signature-mapping errors and returns them as a single *errors.List
// (TC-362). Existing AutoBindType remains for backward compatibility.
func (r *Registry) BindType(name string, rt reflect.Type, opts BindOptions) error {
	if rt == nil {
		return werr.New(werr.CodeASTShape, "BindType: nil reflect.Type")
	}
	if name == "" {
		return werr.New(werr.CodeASTShape, "BindType: empty type name")
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	includeSet := map[string]bool{}
	for _, n := range opts.Include {
		includeSet[n] = true
	}
	excludeSet := map[string]bool{}
	for _, n := range opts.Exclude {
		excludeSet[n] = true
	}

	bt := r.types[name]
	if bt == nil {
		bt = &boundType{name: name, rt: rt, methods: map[string]*boundFunc{}}
		r.types[name] = bt
	} else if bt.rt == nil {
		bt.rt = rt
	}
	// Also register under the auto host-type name so Go-derived values still
	// resolve methods by either name (LANGUAGE.md §2.1 / §4.2.2).
	autoName := types.AutoHostTypeName(rt)
	if _, ok := r.types[autoName]; !ok {
		r.types[autoName] = bt
	}

	var diags werr.List
	for i := 0; i < rt.NumMethod(); i++ {
		m := rt.Method(i)
		if !m.IsExported() {
			continue
		}
		if len(includeSet) > 0 && !includeSet[m.Name] {
			if bt.excluded == nil {
				bt.excluded = map[string]bool{}
			}
			bt.excluded[m.Name] = true
			continue
		}
		if excludeSet[m.Name] {
			if bt.excluded == nil {
				bt.excluded = map[string]bool{}
			}
			bt.excluded[m.Name] = true
			continue
		}
		bf, err := bindMethod(m)
		if err != nil {
			if le, ok := err.(*werr.LangError); ok {
				diags.Add(le)
			} else {
				diags.Add(werr.Newf(werr.CodeASTShape,
					"%s.%s: %v", name, m.Name, err))
			}
			continue
		}
		bf.registry = r
		bf.capability = mergeCaps(opts.Capabilities, bf.capability)
		if opts.Deprecated != "" && bf.deprecated == "" {
			bf.deprecated = opts.Deprecated
		}
		if mo, ok := opts.MethodOverrides[m.Name]; ok {
			bf.capability = mergeCaps(mo.Capabilities, bf.capability)
			if mo.Deprecated != "" {
				bf.deprecated = mo.Deprecated
			}
		}
		bt.methods[m.Name] = bf
	}

	if opts.Constructor != nil {
		if err := registerLiteralCtor(name, opts.Constructor); err != nil {
			diags.Add(werr.Newf(werr.CodeASTShape,
				"BindType(%q): Constructor invalid: %v", name, err))
		}
	}

	return diags.Err()
}

// mergeCaps merges two capability slices, deduplicating while preserving the
// first-seen order so deterministic behavior is preserved.
func mergeCaps(a, b []string) []string {
	if len(a) == 0 {
		return append([]string(nil), b...)
	}
	if len(b) == 0 {
		return append([]string(nil), a...)
	}
	seen := make(map[string]bool, len(a)+len(b))
	out := make([]string, 0, len(a)+len(b))
	for _, c := range a {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	for _, c := range b {
		if !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// registerLiteralCtor adapts a user-supplied constructor (`func(string) (T, error)`)
// into a types.LiteralConstructor and registers it under the given short name.
func registerLiteralCtor(name string, ctor any) error {
	cv := reflect.ValueOf(ctor)
	ct := cv.Type()
	if ct.Kind() != reflect.Func {
		return werr.Newf(werr.CodeASTShape,
			"Constructor must be a func, got %s", ct.Kind())
	}
	if ct.NumIn() != 1 || ct.In(0).Kind() != reflect.String {
		return werr.Newf(werr.CodeASTShape,
			"Constructor must accept exactly one string argument, got %s", ct.String())
	}
	if ct.NumOut() != 2 {
		return werr.Newf(werr.CodeASTShape,
			"Constructor must return (T, error), got %d outs", ct.NumOut())
	}
	if !isErrorType(ct.Out(1)) {
		return werr.Newf(werr.CodeASTShape,
			"Constructor: second return must be error, got %s", ct.Out(1))
	}
	fn := func(raw string) (any, error) {
		out := cv.Call([]reflect.Value{reflect.ValueOf(raw)})
		if !out[1].IsNil() {
			return nil, out[1].Interface().(error)
		}
		return out[0].Interface(), nil
	}
	// Index by Go output type so the overload picker can coerce string args
	// at call time (TC-648).
	return types.RegisterLiteralConstructorTyped(name, fn, ct.Out(0))
}

// bindOne validates impl and produces a boundFunc.
func bindOne(name string, impl any, pure bool, caps []string) (*boundFunc, error) {
	if impl == nil {
		return nil, werr.Newf(werr.CodeASTShape, "nil impl for %q", name)
	}
	iv := reflect.ValueOf(impl)
	it := iv.Type()
	if it.Kind() != reflect.Func {
		return nil, werr.Newf(werr.CodeASTShape, "%q impl must be func, got %s", name, it.Kind())
	}
	bf := &boundFunc{
		name:       name,
		impl:       iv,
		variadic:   it.IsVariadic(),
		pure:       pure,
		capability: caps,
	}
	ctxT := reflect.TypeOf((*context.Context)(nil)).Elem()
	for i := 0; i < it.NumIn(); i++ {
		p := it.In(i)
		if !bf.wantsCtx && i == 0 && p.Implements(ctxT) {
			bf.wantsCtx = true
			continue
		}
		// Env injection: an Env-typed parameter at the first non-ctx position.
		if !bf.wantsEnv && p == envType {
			bf.wantsEnv = true
			continue
		}
		bf.inTypes = append(bf.inTypes, p)
	}
	for i := 0; i < it.NumOut(); i++ {
		bf.outTypes = append(bf.outTypes, it.Out(i))
	}
	return bf, nil
}

// bindMethod binds a reflect.Method.
func bindMethod(m reflect.Method) (*boundFunc, error) {
	iv := m.Func
	it := iv.Type()
	bf := &boundFunc{name: m.Name, impl: iv, variadic: it.IsVariadic()}
	// For method values via reflect.Method, In(0) is receiver; skip it.
	ctxT := reflect.TypeOf((*context.Context)(nil)).Elem()
	for i := 0; i < it.NumIn(); i++ {
		if i == 0 {
			continue
		}
		p := it.In(i)
		if !bf.wantsCtx && i == 1 && p.Implements(ctxT) {
			bf.wantsCtx = true
			continue
		}
		if !bf.wantsEnv && p == envType {
			bf.wantsEnv = true
			continue
		}
		bf.inTypes = append(bf.inTypes, p)
	}
	for i := 0; i < it.NumOut(); i++ {
		bf.outTypes = append(bf.outTypes, it.Out(i))
	}
	return bf, nil
}

// isPkgReceiver tests whether v is a package marker value.
func isPkgReceiver(v types.Value) (string, bool) {
	if v.TypeName() != "__pkg__" {
		return "", false
	}
	type pkgRef struct{ Name string }
	if pr, ok := v.Go().(pkgRef); ok {
		return pr.Name, true
	}
	// Fallback via reflect (handles unexported type identity cross-package).
	rv := reflect.ValueOf(v.Go())
	if rv.Kind() == reflect.Struct {
		f := rv.FieldByName("Name")
		if f.IsValid() && f.Kind() == reflect.String {
			return f.String(), true
		}
	}
	return "", false
}

// capCtxKey is the context key holding the granted capability set.
type capCtxKey struct{}

// WithCapabilities returns a derived context that carries the granted
// capability set. The runtime injects capabilities here before invoking
// host functions; bound functions whose Capabilities slice contains a name
// not present in the set are rejected with E_CAPABILITY (LANGUAGE.md §5.5
// / §10.2 / TC-440-441).
func WithCapabilities(ctx context.Context, caps map[string]bool) context.Context {
	return context.WithValue(ctx, capCtxKey{}, caps)
}

func capsFromCtx(ctx context.Context) map[string]bool {
	if ctx == nil {
		return nil
	}
	v, _ := ctx.Value(capCtxKey{}).(map[string]bool)
	return v
}

// checkCaps returns nil when every required capability is granted.
func checkCaps(ctx context.Context, name string, required []string, path string) error {
	if len(required) == 0 {
		return nil
	}
	granted := capsFromCtx(ctx)
	for _, c := range required {
		if !granted[c] {
			return werr.Newf(werr.CodeCapability,
				"capability %q not granted for %q", c, name).WithPath(path)
		}
	}
	return nil
}

// Invoke dispatches op on the receiver. It implements runtime.HostRegistry.
func (r *Registry) Invoke(ctx context.Context, op string, recv types.Value,
	args []types.Value, path string) (types.Value, error) {
	return r.InvokeAt(ctx, capability.V1, op, recv, args, path)
}

// InvokeAt 与 Invoke 相同，宿主函数与方法的参数、结果按 level 映射：v2 下 Go 的 int、uint
// 结果是独立的 int、uint 类型，v1 的 int 结果是 int64。
func (r *Registry) InvokeAt(ctx context.Context, level capability.Level, op string, recv types.Value,
	args []types.Value, path string) (types.Value, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	// Package receiver path.
	if pkgName, ok := isPkgReceiver(recv); ok {
		pkg, ok := r.packages[pkgName]
		if !ok {
			return types.Value{}, werr.Newf(werr.CodeSymbol,
				"package %q not found", pkgName).WithPath(path)
		}
		fn, ok := pkg.funcs[op]
		if !ok {
			return types.Value{}, werr.Newf(werr.CodeSymbol,
				"function %q not found in package %q", op, pkgName).WithPath(path)
		}
		if err := checkCaps(ctx, fn.name, fn.capability, path); err != nil {
			return types.Value{}, err
		}
		return fn.call(ctx, level, nil, args, path)
	}
	// Type method path.
	typName := recv.TypeName()
	// Builtin error.Error() method (§2.5 / §9.1).
	if typName == types.TError && op == "Error" && len(args) == 0 {
		if e, ok := recv.Go().(error); ok && e != nil {
			return types.NewValue(types.TString, e.Error()), nil
		}
		return types.NewValue(types.TString, ""), nil
	}
	if bt, ok := r.types[typName]; ok {
		// Overload dispatch first (§2.5).
		if set, ok := bt.overloads[op]; ok {
			fn, err := pickOverload(set, args)
			if err != nil {
				return types.Value{}, err.WithPath(path)
			}
			if recv.IsNull() {
				return types.Value{}, werr.Newf(werr.CodeNilReceiver,
					"receiver is null for method %q on %s", op, typName).WithPath(path)
			}
			if err := checkCaps(ctx, fn.name, fn.capability, path); err != nil {
				return types.Value{}, err
			}
			return fn.call(ctx, level, &recv, args, path)
		}
		if fn, ok := bt.methods[op]; ok {
			// Nil receiver check per §9.1.2.
			if recv.IsNull() {
				return types.Value{}, werr.Newf(werr.CodeNilReceiver,
					"receiver is null for method %q on %s", op, typName).WithPath(path)
			}
			if err := checkCaps(ctx, fn.name, fn.capability, path); err != nil {
				return types.Value{}, err
			}
			return fn.call(ctx, level, &recv, args, path)
		}
		// Method was explicitly filtered out by BindOptions Include/Exclude
		// (TC-361): fire E_SYMBOL to mark the name as unbound.
		if bt.excluded[op] {
			return types.Value{}, werr.Newf(werr.CodeSymbol,
				"method %q is not bound on %s (excluded by BindOptions)",
				op, typName).WithPath(path)
		}
	}
	// Null receiver with unknown type: if any bound type has op as a method,
	// treat it as nil-receiver error instead of operator-not-found (§9.1.2).
	if recv.IsNull() {
		for _, bt := range r.types {
			if _, ok := bt.methods[op]; ok {
				return types.Value{}, werr.Newf(werr.CodeNilReceiver,
					"receiver is null for method %q", op).WithPath(path)
			}
		}
	}
	return types.Value{}, werr.Newf(werr.CodeOperatorNotFound,
		"no binding for operator %q on %s", op, typName).WithPath(path)
}

// reflectToTypeNameAt 按语义级别映射宿主签名里的 Go 类型：v2 的 int、uint 是独立的
// int、uint 类型，v1 的 int 是 int64。
func reflectToTypeNameAt(level capability.Level, t reflect.Type) string {
	if level == capability.V2 {
		switch t.Kind() {
		case reflect.Int:
			return types.TInt
		case reflect.Uint:
			return types.TUint
		}
	}
	return reflectToTypeName(t)
}

// reflectToTypeName mirrors wrapResult's primitive table for derivation of
// business return types from a host function signature.
func reflectToTypeName(t reflect.Type) string {
	switch t.Kind() {
	case reflect.Int8:
		return types.TInt8
	case reflect.Int16:
		return types.TInt16
	case reflect.Int32:
		return types.TInt32
	case reflect.Int64, reflect.Int:
		return types.TInt64
	case reflect.Uint8:
		return types.TUint8
	case reflect.Uint16:
		return types.TUint16
	case reflect.Uint32:
		return types.TUint32
	case reflect.Uint64:
		return types.TUint64
	case reflect.Float32:
		return types.TFloat32
	case reflect.Float64:
		return types.TFloat64
	case reflect.Bool:
		return types.TBoolean
	case reflect.String:
		return types.TString
	}
	return types.AutoHostTypeName(t)
}

// businessReturnTypes returns the function's return types with the trailing
// error type omitted.
func (bf *boundFunc) businessReturnTypes() []string {
	out := []string{}
	for _, t := range bf.outTypes {
		if isErrorType(t) {
			continue
		}
		out = append(out, reflectToTypeName(t))
	}
	return out
}

// call invokes the bound function via reflect, handling ctx and variadic.
func (bf *boundFunc) call(ctx context.Context, level capability.Level, recv *types.Value,
	args []types.Value, path string) (types.Value, error) {
	in := []reflect.Value{}
	if recv != nil {
		in = append(in, reflect.ValueOf(recv.Go()))
	}
	if bf.wantsCtx {
		in = append(in, reflect.ValueOf(ctx))
	}
	if bf.wantsEnv {
		in = append(in, reflect.ValueOf(Env{Caps: capsFromCtx(ctx), Path: path}))
	}
	// Expect len(args) == len(bf.inTypes) (for non-variadic), or >= len-1 for variadic.
	expected := len(bf.inTypes)
	if bf.variadic {
		if len(args) < expected-1 {
			return types.Value{}, werr.Newf(werr.CodeType,
				"%q expects >= %d args, got %d", bf.name, expected-1, len(args)).WithPath(path)
		}
	} else if len(args) != expected {
		return types.Value{}, werr.Newf(werr.CodeType,
			"%q expects %d args, got %d", bf.name, expected, len(args)).WithPath(path)
	}

	var outArgs []*preparedOutArg
	outByName := map[string]*preparedOutArg{}
	queuedOut := map[string]bool{}
	for i, a := range args {
		var target reflect.Type
		if bf.variadic && i >= expected-1 {
			target = bf.inTypes[expected-1].Elem()
		} else {
			target = bf.inTypes[i]
		}
		rv, outArg, err := coerceArg(level, a, target, outByName, bf.registry)
		if err != nil {
			return types.Value{}, werr.Newf(werr.CodeType,
				"%q arg %d: %v", bf.name, i, err).WithPath(path)
		}
		if outArg != nil && !queuedOut[outArg.arg.Name] {
			outArgs = append(outArgs, outArg)
			queuedOut[outArg.arg.Name] = true
		}
		in = append(in, rv)
	}

	limits := types.LimitsFrom(ctx)
	if bf.guard != nil && limits != (types.Limits{}) {
		guardArgs := make([]any, 0, len(args))
		for _, rv := range in[len(in)-len(args):] {
			guardArgs = append(guardArgs, rv.Interface())
		}
		if err := runGuard(bf, limits, guardArgs, path); err != nil {
			return types.Value{}, err
		}
	}
	impl := bf.impl
	if level == capability.V2 && bf.implV2.IsValid() {
		impl = bf.implV2
	}
	out, panicErr := safeCall(impl, in, bf.name, path)
	if panicErr != nil {
		return types.Value{}, panicErr
	}
	for i, ov := range out {
		if isErrorType(bf.outTypes[i]) || !ov.IsValid() || !ov.CanInterface() {
			continue
		}
		if err := limits.CheckValue(ov.Interface()); err != nil {
			return types.Value{}, budgetError(bf.name, path, err)
		}
	}
	for _, outArg := range outArgs {
		if err := outArg.commit(); err != nil {
			if le, ok := err.(*werr.LangError); ok {
				return types.Value{}, le.WithPath(path)
			}
			return types.Value{}, err
		}
	}
	// Result shapes (Go-style explicit error returns, no auto short-circuit):
	//   ()                          → null
	//   (error)                     → error typed value (null if nil)
	//   (T) where T not error       → wrapResult(T)
	//   (T, error)                  → tuple<T, error>
	//   (T1,...,Tn)                 → tuple<T1,...,Tn>
	//   (T1,...,Tn, error)          → tuple<T1,...,Tn, error>
	// Host panics surface as werr.CodePanic (handled by safeCall above).
	if len(out) == 0 {
		v, _ := types.NewNull()
		return v, nil
	}
	if len(out) == 1 {
		if isErrorType(bf.outTypes[0]) {
			return errValue(out[0]), nil
		}
		return bf.wrapResultAt(level, out[0]), nil
	}
	// Multi-return: always tuple. If last return is error, include it as a
	// typed `error` slot; otherwise treat all as data slots.
	last := len(out) - 1
	hasErr := isErrorType(bf.outTypes[last])
	names := make([]string, len(out))
	vals := make([]any, len(out))
	for i, ov := range out {
		if i == last && hasErr {
			ev := errValue(ov)
			names[i] = types.TError
			vals[i] = ev.Go()
			continue
		}
		wv := bf.wrapResultAt(level, ov)
		names[i] = wv.TypeName()
		vals[i] = wv.Go()
	}
	return types.NewValue(types.TupleType(names), vals), nil
}

// runGuard runs a FuncSpec.Guard; a panic in it fails the call like a panic
// in the function itself.
func runGuard(bf *boundFunc, limits types.Limits, args []any, path string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = werr.Newf(werr.CodePanic, "%q size check panicked: %v", bf.name, r).WithPath(path)
		}
	}()
	if err := bf.guard(limits, args); err != nil {
		return budgetError(bf.name, path, err)
	}
	return nil
}

// budgetError names the host function in a size-limit error and keeps
// E_BUDGET as its code.
func budgetError(name, path string, err error) error {
	if le, ok := err.(*werr.LangError); ok {
		return werr.Newf(le.Code, "%s: %s", name, le.Message).WithPath(path)
	}
	return werr.Newf(werr.CodeBudget, "%s: %v", name, err).WithPath(path)
}

// errValue converts an error-typed reflect.Value into a wflang Value. A nil
// error becomes a typed null<error>; a non-nil error keeps the underlying Go
// error reachable via the `error` type for downstream `err.Error()` calls.
func errValue(rv reflect.Value) types.Value {
	if !rv.IsValid() || rv.IsNil() {
		return types.NewValue(types.TError, nil)
	}
	e, _ := rv.Interface().(error)
	return types.NewValue(types.TError, e)
}

// isErrorType is true for types implementing error.
func isErrorType(t reflect.Type) bool {
	return t.Implements(reflect.TypeOf((*error)(nil)).Elem())
}

// wrapResultAt 按语义级别包装宿主函数的结果：v2 下 Go 的 int、uint 是独立的 int、uint 类型
// （载体仍是 Go 的 int、uint），v1 的 int 折成 int64。
func wrapResultAt(level capability.Level, v reflect.Value) types.Value {
	if level == capability.V2 && v.IsValid() && v.CanInterface() {
		switch x := v.Interface().(type) {
		case int:
			return types.NewValue(types.TInt, x)
		case uint:
			return types.NewValue(types.TUint, x)
		}
	}
	return wrapResult(v)
}

// wrapResultAt 在 v2 下先识别宿主返回的具名类型（type Status string 等，descriptor 登记过的）：
// 结果带 descriptor 的语言类型名、载体是底层类型的值，与 v2 程序里同类型的值（常量、转换、载荷解码）
// 类型名一致，可以直接比较与运算。其余结果（包括整个 v1）按 wrapResultAt 包装。
func (bf *boundFunc) wrapResultAt(level capability.Level, v reflect.Value) types.Value {
	if level == capability.V2 && bf.registry != nil {
		if named, ok := bf.registry.wrapNamedResult(v); ok {
			return named
		}
	}
	return wrapResultAt(level, v)
}

// wrapNamedResult 包装 Go 的具名基础类型，以及元素是基础类型的具名 slice、map（见 boundFunc.wrapResultAt）。
func (r *Registry) wrapNamedResult(v reflect.Value) (types.Value, bool) {
	if !v.IsValid() || !v.CanInterface() {
		return types.Value{}, false
	}
	t := v.Type()
	if t.PkgPath() == "" || t.Name() == "" {
		return types.Value{}, false
	}
	var carrier reflect.Type
	switch kind := t.Kind(); {
	case kind == reflect.Slice && isScalarKind(t.Elem().Kind()):
		carrier = reflect.SliceOf(t.Elem())
	case kind == reflect.Map && t.Key().Kind() == reflect.String && isScalarKind(t.Elem().Kind()):
		carrier = reflect.MapOf(t.Key(), t.Elem())
	case isScalarKind(kind):
	default:
		return types.Value{}, false
	}
	descriptor, ok := r.Descriptor(types.AutoHostTypeName(t))
	if !ok || descriptor.Kind != types.TypeKindAlias {
		return types.Value{}, false
	}
	if carrier == nil {
		under, ok := r.UnderlyingAt(capability.V2, descriptor.ID)
		if !ok {
			return types.Value{}, false
		}
		var err error
		if carrier, err = primitiveReflectType(under); err != nil {
			return types.Value{}, false
		}
	}
	if !t.ConvertibleTo(carrier) {
		return types.Value{}, false
	}
	return types.NewValue(descriptor.LanguageName, v.Convert(carrier).Interface()), true
}

func isScalarKind(k reflect.Kind) bool {
	switch k {
	case reflect.Bool, reflect.String, reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64, reflect.Float32, reflect.Float64:
		return true
	}
	return false
}

// wrapResult produces a typed Value from a reflect.Value result.
func wrapResult(v reflect.Value) types.Value {
	if !v.IsValid() {
		nv, _ := types.NewNull()
		return nv
	}
	g := v.Interface()
	if g == nil {
		nv, _ := types.NewNull()
		return nv
	}
	switch x := g.(type) {
	case types.Value:
		return x
	case int:
		return types.NewValue(types.TInt64, int64(x))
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
	}
	// Auto host type.
	return types.NewValue(types.AutoHostTypeName(v.Type()), g)
}

type preparedOutArg struct {
	arg          *types.OutArg
	ptr          reflect.Value
	template     types.Value
	registry     *Registry
	mapSurrogate bool
	level        capability.Level
}

func (p preparedOutArg) commit() error {
	elem := p.ptr.Elem()
	var next types.Value
	if p.mapSurrogate {
		raw, err := json.Marshal(elem.Interface())
		if err != nil {
			return werr.Newf(werr.CodeType, "out %q cannot encode map surrogate: %v", p.arg.Name, err)
		}
		decoded, err := p.registry.DecodeJSONValueAt(p.level, p.template.TypeName(), raw)
		if err != nil {
			return err
		}
		next = decoded
	} else if p.registry != nil {
		if _, ok := p.registry.Descriptor(p.template.TypeName()); ok {
			decoded, err := p.registry.ImportGoValueAt(p.level, p.template.TypeName(), elem.Interface())
			if err != nil {
				return err
			}
			next = decoded
		}
	}
	if next.TypeName() == "" {
		if _, ok := types.AsRecord(p.template); ok {
			merged, err := mergeReflectValue(p.template, elem)
			if err != nil {
				return err
			}
			next = merged
		} else if p.arg.TypeName != "" {
			next = types.NewValue(p.arg.TypeName, elem.Interface())
		} else {
			next = wrapResultAt(p.level, elem)
		}
	}
	if p.arg.Commit == nil {
		return werr.Newf(werr.CodeRuntime, "out %q has no commit hook", p.arg.Name)
	}
	if err := p.arg.Commit(next); err != nil {
		if le, ok := err.(*werr.LangError); ok {
			return le
		}
		return err
	}
	return nil
}

// coerceArg converts a typed Value into a reflect.Value of target type.
func coerceArg(level capability.Level, v types.Value, target reflect.Type, outByName map[string]*preparedOutArg, registry *Registry) (reflect.Value, *preparedOutArg, error) {
	if out, ok := v.Go().(*types.OutArg); ok && v.TypeName() == types.TOut {
		if level == capability.V2 && out.Current.Go() != nil {
			// v2：out 的当前值初始化宿主指针，同样拆开装箱的 any 槽位。
			unboxed := *out
			unboxed.Current = unboxArg(out.Current)
			out = &unboxed
		}
		rv, prepared, err := prepareOutArg(out, target, outByName, registry)
		if prepared != nil {
			prepared.level = level
		}
		return rv, prepared, err
	}
	if level != capability.V2 || target == languageValueType {
		rv, err := coerce(v, target)
		return rv, nil, err
	}
	// v2：宿主函数的参数拆箱，拆箱后再断言没有 types.Value 漏给宿主。
	rv, err := coerce(unboxArg(v), target)
	if err != nil {
		return rv, nil, err
	}
	if path, leaked := boxedLeak(rv); leaked {
		return reflect.Value{}, nil, leakError(path)
	}
	return rv, nil, nil
}

func prepareOutArg(out *types.OutArg, target reflect.Type, outByName map[string]*preparedOutArg, registry *Registry) (reflect.Value, *preparedOutArg, error) {
	if target.Kind() != reflect.Pointer && target.Kind() != reflect.Interface {
		return reflect.Value{}, nil, werr.Newf(werr.CodeType,
			"out %q requires pointer or interface target, got %s", out.Name, target)
	}
	if outByName != nil {
		if prepared, ok := outByName[out.Name]; ok {
			rv, err := prepared.valueForTarget(target)
			return rv, prepared, err
		}
	}
	cur := out.Current
	curVal := reflect.Value{}
	if cur.Go() != nil {
		curVal = reflect.ValueOf(cur.Go())
	}
	var elemType reflect.Type
	if target.Kind() == reflect.Pointer {
		elemType = target.Elem()
	} else {
		if !curVal.IsValid() {
			return reflect.Value{}, nil, werr.Newf(werr.CodeType,
				"out %q passed to interface target requires a typed current value", out.Name)
		}
		elemType = curVal.Type()
	}
	ptr := reflect.New(elemType)
	mapSurrogate := false
	if curVal.IsValid() {
		_, hasDescriptor := registryDescriptor(registry, cur.TypeName())
		_, isRecord := types.AsRecord(cur)
		if isRecord && hasDescriptor && isStringAnyMap(elemType) {
			ptr.Elem().Set(reflect.MakeMap(elemType))
			mapSurrogate = true
		} else if isRecord || hasDescriptor {
			materialized, err := materializeValue(cur, elemType)
			if err != nil {
				return reflect.Value{}, nil, werr.Newf(werr.CodeType,
					"out %q current value %s cannot initialize %s: %v",
					out.Name, cur.TypeName(), elemType, err)
			}
			ptr.Elem().Set(materialized)
		} else if curVal.Type().AssignableTo(elemType) {
			ptr.Elem().Set(curVal)
		} else if curVal.Type().ConvertibleTo(elemType) {
			ptr.Elem().Set(curVal.Convert(elemType))
		} else {
			return reflect.Value{}, nil, werr.Newf(werr.CodeType,
				"out %q current value %s cannot initialize %s",
				out.Name, cur.TypeName(), elemType)
		}
	}
	if target.Kind() == reflect.Interface && !mapSurrogate {
		// out 形参声明为 interface{}（宿主方法用 `out any`）时，目标是 record 且有 descriptor：
		// 走 map[string]any surrogate，宿主按普通 Go map 解码，commit 再按 template 类型
		// 还原成 record。标量目标保持原有 materialize 路径不变。
		if _, hasDescriptor := registryDescriptor(registry, cur.TypeName()); hasDescriptor {
			if _, isRecord := types.AsRecord(cur); isRecord {
				mapType := reflect.TypeOf(map[string]any{})
				ptr = reflect.New(mapType)
				ptr.Elem().Set(reflect.MakeMap(mapType))
				mapSurrogate = true
			}
		}
	}
	if target.Kind() == reflect.Interface {
		if !ptr.Type().AssignableTo(target) {
			return reflect.Value{}, nil, werr.Newf(werr.CodeType,
				"out %q pointer %s cannot satisfy %s", out.Name, ptr.Type(), target)
		}
		prepared := &preparedOutArg{arg: out, ptr: ptr, template: cur, registry: registry, mapSurrogate: mapSurrogate}
		if outByName != nil {
			outByName[out.Name] = prepared
		}
		return ptr, prepared, nil
	}
	prepared := &preparedOutArg{arg: out, ptr: ptr, template: cur, registry: registry, mapSurrogate: mapSurrogate}
	if outByName != nil {
		outByName[out.Name] = prepared
	}
	return ptr, prepared, nil
}

func isStringAnyMap(target reflect.Type) bool {
	return target.Kind() == reflect.Map && target.Key().Kind() == reflect.String && target.Elem().Kind() == reflect.Interface && target.Elem().NumMethod() == 0
}

func registryDescriptor(registry *Registry, name string) (types.TypeDescriptor, bool) {
	if registry == nil {
		return types.TypeDescriptor{}, false
	}
	return registry.Descriptor(name)
}

func (p *preparedOutArg) valueForTarget(target reflect.Type) (reflect.Value, error) {
	if target.Kind() != reflect.Pointer && target.Kind() != reflect.Interface {
		return reflect.Value{}, werr.Newf(werr.CodeType,
			"out %q requires pointer or interface target, got %s", p.arg.Name, target)
	}
	if p.ptr.Type().AssignableTo(target) {
		return p.ptr, nil
	}
	if target.Kind() == reflect.Interface && p.ptr.Type().Implements(target) {
		return p.ptr, nil
	}
	return reflect.Value{}, werr.Newf(werr.CodeType,
		"out %q pointer %s cannot satisfy %s", p.arg.Name, p.ptr.Type(), target)
}

var languageValueType = reflect.TypeOf(types.Value{})

// coerce converts a typed Value into a reflect.Value of target type.
func coerce(v types.Value, target reflect.Type) (reflect.Value, error) {
	// A host parameter declared as types.Value receives the language value
	// as is, with its type name (a value held in an `any` variable keeps
	// its dynamic type).
	if target == languageValueType {
		return reflect.ValueOf(v), nil
	}
	// Null -> zero of target if allowed.
	if v.IsNull() || v.Go() == nil {
		if target.Kind() == reflect.Pointer || target.Kind() == reflect.Interface ||
			target.Kind() == reflect.Slice || target.Kind() == reflect.Map {
			return reflect.Zero(target), nil
		}
		return reflect.Value{}, werr.Newf(werr.CodeType,
			"cannot pass null as %s", target)
	}
	if record, ok := types.AsRecord(v); ok {
		if target.Kind() == reflect.Interface && reflect.TypeOf(record).Implements(target) {
			// A host parameter of type any receives the record itself and
			// encodes it through the descriptors (EncodeJSONValue).
			return reflect.ValueOf(record), nil
		}
		return materializeValue(v, target)
	}
	gv := reflect.ValueOf(v.Go())
	if gv.Type().AssignableTo(target) {
		return gv, nil
	}
	if gv.Type().ConvertibleTo(target) {
		return gv.Convert(target), nil
	}
	// Constructor coercion: string → T via registered literal constructor
	// (LANGUAGE.md §7.4 / TC-648).
	if gv.Type().Kind() == reflect.String {
		if ctor, ok := types.LookupConstructorForGoType(target); ok {
			out, err := ctor(gv.String())
			if err != nil {
				return reflect.Value{}, werr.Newf(werr.CodeType,
					"coerce string to %s: %v", target, err)
			}
			ov := reflect.ValueOf(out)
			if ov.Type().AssignableTo(target) {
				return ov, nil
			}
			if ov.Type().ConvertibleTo(target) {
				return ov.Convert(target), nil
			}
		}
	}
	return reflect.Value{}, werr.Newf(werr.CodeType,
		"cannot pass %s as %s", v.TypeName(), target)
}

func materializeValue(value types.Value, target reflect.Type) (reflect.Value, error) {
	if record, ok := types.AsRecord(value); ok {
		if target.Kind() == reflect.Pointer {
			elem, err := materializeRecord(record, target.Elem())
			if err != nil {
				return reflect.Value{}, err
			}
			ptr := reflect.New(target.Elem())
			ptr.Elem().Set(elem)
			return ptr, nil
		}
		return materializeRecord(record, target)
	}
	return materializeCarrier(value.Go(), target)
}

func materializeRecord(record *types.Record, target reflect.Type) (reflect.Value, error) {
	if target.Kind() != reflect.Struct {
		return reflect.Value{}, werr.Newf(werr.CodeType,
			"record %s requires struct target, got %s", record.TypeName(), target)
	}
	out := reflect.New(target).Elem()
	for i := 0; i < target.NumField(); i++ {
		fieldType := target.Field(i)
		if !fieldType.IsExported() {
			continue
		}
		fieldValue, ok := record.Field(fieldType.Name)
		if !ok {
			continue
		}
		materialized, err := materializeValue(fieldValue, fieldType.Type)
		if err != nil {
			return reflect.Value{}, werr.Newf(werr.CodeType,
				"record %s field %s: %v", record.TypeName(), fieldType.Name, err)
		}
		out.Field(i).Set(materialized)
	}
	return out, nil
}

func materializeCarrier(carrier any, target reflect.Type) (reflect.Value, error) {
	if carrier == nil {
		switch target.Kind() {
		case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Map:
			return reflect.Zero(target), nil
		}
		return reflect.Value{}, werr.Newf(werr.CodeType, "cannot materialize null as %s", target)
	}
	if record, ok := carrier.(*types.Record); ok {
		return materializeValue(types.NewValue(record.TypeName(), record), target)
	}
	raw := reflect.ValueOf(carrier)
	if raw.Type().AssignableTo(target) {
		return raw, nil
	}
	if raw.Type().ConvertibleTo(target) {
		return raw.Convert(target), nil
	}
	if target.Kind() == reflect.Slice && raw.Kind() == reflect.Slice {
		out := reflect.MakeSlice(target, raw.Len(), raw.Len())
		for i := 0; i < raw.Len(); i++ {
			item, err := materializeCarrier(raw.Index(i).Interface(), target.Elem())
			if err != nil {
				return reflect.Value{}, err
			}
			out.Index(i).Set(item)
		}
		return out, nil
	}
	if target.Kind() == reflect.Array && raw.Kind() == reflect.Slice && raw.Len() == target.Len() {
		out := reflect.New(target).Elem()
		for i := 0; i < raw.Len(); i++ {
			item, err := materializeCarrier(raw.Index(i).Interface(), target.Elem())
			if err != nil {
				return reflect.Value{}, err
			}
			out.Index(i).Set(item)
		}
		return out, nil
	}
	if target.Kind() == reflect.Map && raw.Kind() == reflect.Map {
		out := reflect.MakeMapWithSize(target, raw.Len())
		iter := raw.MapRange()
		for iter.Next() {
			key, err := materializeCarrier(iter.Key().Interface(), target.Key())
			if err != nil {
				return reflect.Value{}, err
			}
			item, err := materializeCarrier(iter.Value().Interface(), target.Elem())
			if err != nil {
				return reflect.Value{}, err
			}
			out.SetMapIndex(key, item)
		}
		return out, nil
	}
	return reflect.Value{}, werr.Newf(werr.CodeType, "cannot materialize %T as %s", carrier, target)
}

func mergeReflectValue(template types.Value, value reflect.Value) (types.Value, error) {
	record, ok := types.AsRecord(template)
	if !ok {
		return types.NewValue(template.TypeName(), value.Interface()), nil
	}
	for value.Kind() == reflect.Pointer {
		if value.IsNil() {
			return types.NewValue(template.TypeName(), nil), nil
		}
		value = value.Elem()
	}
	if value.Kind() != reflect.Struct {
		return types.Value{}, werr.Newf(werr.CodeType,
			"record %s cannot commit from %s", record.TypeName(), value.Type())
	}
	for i := 0; i < value.NumField(); i++ {
		fieldType := value.Type().Field(i)
		if !fieldType.IsExported() {
			continue
		}
		fieldTemplate, ok := record.Field(fieldType.Name)
		if !ok {
			continue
		}
		merged, err := mergeReflectValue(fieldTemplate, value.Field(i))
		if err != nil {
			return types.Value{}, err
		}
		record.SetField(fieldType.Name, merged)
	}
	return types.NewValue(template.TypeName(), record), nil
}

// safeCall invokes impl.Call(in) with a recover shield so that a host panic is
// converted to an E_PANIC LangError (§10.2). Returning (nil, err) on panic.
func safeCall(impl reflect.Value, in []reflect.Value, name, path string) (out []reflect.Value, panicErr error) {
	defer func() {
		if r := recover(); r != nil {
			le := werr.Newf(werr.CodePanic, "%q panicked: %v", name, r).WithPath(path)
			// Preserve the error chain when the panic value is an error, so host-side
			// typed errors survive the E_PANIC wrapping and remain matchable via
			// errors.As/errors.Is through LangError.Unwrap.
			if err, ok := r.(error); ok {
				le.Cause = err
			}
			panicErr = le
		}
	}()
	out = impl.Call(in)
	return out, nil
}

// RequiredCapabilities returns the capability list declared on the named
// package function (LANGUAGE.md §5.5 / §10.2). Returns nil if the package or
// function is unknown, or if no capabilities are required.
func (r *Registry) RequiredCapabilities(pkg, op string) []string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bp, ok := r.packages[pkg]
	if !ok {
		return nil
	}
	fn, ok := bp.funcs[op]
	if !ok {
		return nil
	}
	return append([]string(nil), fn.capability...)
}

// PackageFunctions returns a snapshot of the function-name set of the named
// package. The map values are placeholders; callers should treat the keys as
// the authoritative set. Returns nil if the package is unknown.
func (r *Registry) PackageFunctions(pkg string) map[string]any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bp, ok := r.packages[pkg]
	if !ok {
		return nil
	}
	out := make(map[string]any, len(bp.funcs))
	for k := range bp.funcs {
		out[k] = struct{}{}
	}
	return out
}

// FuncMeta is a read-only descriptor for a registered Go function.
// Used by the compiler to build CallPlan and by lint/explain passes.
// LANGUAGE.md §5.8 / §7.7 / §13.2.
type FuncMeta struct {
	Name         string
	GoFunc       any      // for package functions
	GoMethod     any      // for methods
	ReceiverKind string   // "package" | "method" | "auto"
	PackageName  string   // for package functions
	TypeName     string   // for methods
	ParamTypes   []string // language-visible param types (after stripping ctx/env)
	ReturnTypes  []string // business return types (excluding error)
	HasError     bool
	WantsEnv     bool
	WantsCtx     bool
	Capabilities []string
	Deprecated   string
}

// LookupPackageFunc returns the metadata of a package function or nil if absent.
func (r *Registry) LookupPackageFunc(pkg, op string) *FuncMeta {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bp, ok := r.packages[pkg]
	if !ok {
		return nil
	}
	bf, ok := bp.funcs[op]
	if !ok {
		return nil
	}
	return bf.toMeta("package", pkg, "")
}

// LookupTypeMethod returns the metadata of a type method or nil if absent.
// typeName is the auto host-type name (e.g. "*pkg.T").
func (r *Registry) LookupTypeMethod(typeName, op string) *FuncMeta {
	r.mu.RLock()
	defer r.mu.RUnlock()
	bt, ok := r.types[typeName]
	if !ok {
		return nil
	}
	bf, ok := bt.methods[op]
	if !ok {
		return nil
	}
	return bf.toMeta("method", "", typeName)
}

// DeprecationOf returns the deprecation guidance string, or "" when none.
func (r *Registry) DeprecationOf(pkg, op string) string {
	if m := r.LookupPackageFunc(pkg, op); m != nil {
		return m.Deprecated
	}
	return ""
}

// toMeta projects a boundFunc into a FuncMeta. caller-side types are derived
// via reflectToTypeName so the language-visible type names match wrapResult.
func (bf *boundFunc) toMeta(kind, pkgName, typeName string) *FuncMeta {
	pt := make([]string, 0, len(bf.inTypes))
	for _, t := range bf.inTypes {
		pt = append(pt, reflectToTypeName(t))
	}
	rt := bf.businessReturnTypes()
	hasErr := false
	for _, t := range bf.outTypes {
		if isErrorType(t) {
			hasErr = true
			break
		}
	}
	m := &FuncMeta{
		Name:         bf.name,
		ReceiverKind: kind,
		PackageName:  pkgName,
		TypeName:     typeName,
		ParamTypes:   pt,
		ReturnTypes:  rt,
		HasError:     hasErr,
		WantsCtx:     bf.wantsCtx,
		WantsEnv:     bf.wantsEnv,
		Capabilities: append([]string(nil), bf.capability...),
		Deprecated:   bf.deprecated,
	}
	if kind == "method" {
		m.GoMethod = bf.impl.Interface()
	} else {
		m.GoFunc = bf.impl.Interface()
	}
	return m
}
