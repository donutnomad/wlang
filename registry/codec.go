package registry

import (
	"bytes"
	"encoding/json"
	"fmt"
	"github.com/donutnomad/wlang/capability"
	"reflect"
	"strconv"
	"strings"

	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// DecodeJSONValue decodes one persisted JSON payload through the registry's
// descriptor graph. Integer widths and named DTO identity remain intact.
//
// DecodeJSONValue 按 wflang/v1 解码，等于 DecodeJSONValueAt(capability.V1, ...)。
func (r *Registry) DecodeJSONValue(typeName string, raw json.RawMessage) (types.Value, error) {
	return r.DecodeJSONValueAt(capability.V1, typeName, raw)
}

// DecodeJSONValueAt 按语义级别解码。v2 下指向非结构体的指针（*int、*Status、*[]T）解码成
// 真实的指针单元（carrier 是 Go 指针），按地址比较、可以解引用；v1 解码成指向的值本身（冻结）。
// 指向结构体的指针在两个级别都是共享的 *types.Record。
func (r *Registry) DecodeJSONValueAt(level capability.Level, typeName string, raw json.RawMessage) (types.Value, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return types.Value{}, decodeError("/", "empty JSON payload for %s", typeName)
	}
	id, ok := r.resolveCodecType(level, typeName)
	if !ok {
		return types.Value{}, codecError("/", "type %q has no JSON descriptor", typeName)
	}
	return r.decodeJSONByID(level, id, raw, "/")
}

// EncodeJSONValue encodes a runtime value through the same descriptor graph
// used by DecodeJSONValue.
func (r *Registry) EncodeJSONValue(value types.Value) (json.RawMessage, error) {
	return r.EncodeJSONValueAt(capability.V1, value)
}

// EncodeJSONValueAt 按语义级别编码：v2 的值可以带 int、uint 类型名；v1 没有这两个类型，
// 它们的类型名仍报没有 JSON descriptor。
func (r *Registry) EncodeJSONValueAt(level capability.Level, value types.Value) (json.RawMessage, error) {
	id, ok := r.resolveCodecType(level, value.TypeName())
	if !ok {
		return nil, codecError("/", "type %q has no JSON descriptor", value.TypeName())
	}
	if err := r.validateValueByID(level, id, value, "/", map[*types.Record]bool{}); err != nil {
		return nil, err
	}
	carrier, err := r.encodeCarrierByID(level, id, value.Go(), "/", map[any]bool{})
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(carrier)
	if err != nil {
		return nil, codecError("/", "encode %s: %v", value.TypeName(), err)
	}
	return raw, nil
}

// ValidateValue verifies both a WLang type identity and its host-independent
// carrier graph against the registered descriptor.
func (r *Registry) ValidateValue(typeName string, value types.Value, path string) error {
	return r.ValidateValueAt(capability.V1, typeName, value, path)
}

// ValidateValueAt 按语义级别校验（见 EncodeJSONValueAt）。
func (r *Registry) ValidateValueAt(level capability.Level, typeName string, value types.Value, path string) error {
	id, ok := r.resolveCodecType(level, typeName)
	if !ok {
		return codecError(path, "type %q has no descriptor", typeName)
	}
	return r.validateValueByID(level, id, value, path, map[*types.Record]bool{})
}

func (r *Registry) validateValueByID(level capability.Level, id string, value types.Value, path string, seen map[*types.Record]bool) error {
	if id == types.TAny {
		// any holds a value of every type, as in Go.
		return nil
	}
	if value.TypeName() == types.TNull {
		if r.isNullableTypeID(level, id) {
			return nil
		}
		return codecError(path, "type %s does not accept null", r.languageNameForTypeID(level, id))
	}
	expected := r.languageNameForTypeID(level, id)
	if value.TypeName() != expected && !r.assignableToNamed(level, id, value.TypeName()) &&
		!r.assignableFromNamed(level, expected, value.TypeName()) {
		return codecError(path, "expected %s, got %s", expected, value.TypeName())
	}
	return r.validateCarrierByID(level, id, value.Go(), path, seen)
}

// assignableToNamed reports whether a value of the unnamed type typeName may
// be stored as the named type id, as Go assigns []int64{1} to a field of type
// Amounts []int64: the named type's underlying type is typeName itself.
func (r *Registry) assignableToNamed(level capability.Level, id, typeName string) bool {
	descriptor, ok := r.collectionDescriptor(level, id)
	if !ok || descriptor.Kind != types.TypeKindAlias || r.languageNameForTypeID(level, descriptor.Underlying) != typeName {
		return false
	}
	// v2：只有 slice、map 的具名类型与底层类型之间可以隐式赋值；具名基础类型（Status 与 string）
	// 是不同的类型，没有隐式转换（无类型常量在翻译期已经带上具名类型）。
	return level != capability.V2 || r.isCompositeID(level, descriptor.Underlying)
}

// assignableFromNamed 是 v2 下反方向的隐式赋值：具名 slice、map 的值存进底层类型（[]string）的位置。
func (r *Registry) assignableFromNamed(level capability.Level, expected, typeName string) bool {
	if level != capability.V2 {
		return false
	}
	under, ok := r.UnderlyingAt(level, typeName)
	return ok && under == expected && r.isCompositeID(level, under)
}

func (r *Registry) isCompositeID(level capability.Level, id string) bool {
	descriptor, ok := r.collectionDescriptor(level, id)
	return ok && (descriptor.Kind == types.TypeKindSlice || descriptor.Kind == types.TypeKindMap)
}

// seen 记录已经校验过的结构体（按 *types.Record 地址）。经指针相互引用或自环的结构体只校验
// 一次，不会无限递归（Go 允许经指针成环，栈溢出会打崩宿主进程）。
func (r *Registry) validateCarrierByID(level capability.Level, id string, carrier any, path string, seen map[*types.Record]bool) error {
	if isBuiltinTypeIDAt(level, id) {
		return validateBuiltinCarrier(id, carrier, path)
	}
	descriptor, ok := r.collectionDescriptor(level, id)
	if !ok {
		return codecError(path, "type descriptor %q is not defined", id)
	}
	switch descriptor.Kind {
	case types.TypeKindAlias:
		return r.validateCarrierByID(level, descriptor.Underlying, carrier, path, seen)
	case types.TypeKindPointer:
		if carrier == nil {
			return nil
		}
		if _, ok := carrier.(*types.Record); !ok {
			carrier = indirectCarrier(carrier)
		}
		if carrier == nil {
			return nil
		}
		return r.validateCarrierByID(level, descriptor.Elem, carrier, path, seen)
	case types.TypeKindSlice, types.TypeKindArray:
		carrier = indirectCarrier(carrier)
		if carrier == nil {
			if descriptor.Kind == types.TypeKindSlice {
				return nil
			}
			return codecError(path, "validate %s: null array", descriptor.LanguageName)
		}
		value := reflect.ValueOf(carrier)
		if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
			return codecError(path, "validate %s: expected array carrier, got %T", descriptor.LanguageName, carrier)
		}
		if descriptor.Kind == types.TypeKindArray && int64(value.Len()) != descriptor.Length {
			return codecError(path, "validate %s: array length %d, want %d", descriptor.LanguageName, value.Len(), descriptor.Length)
		}
		for i := 0; i < value.Len(); i++ {
			if err := r.validateCarrierByID(level, descriptor.Elem, value.Index(i).Interface(), codecIndexPath(path, i), seen); err != nil {
				return err
			}
		}
		return nil
	case types.TypeKindMap:
		carrier = indirectCarrier(carrier)
		if carrier == nil {
			return nil
		}
		if !r.descriptorHasStringUnderlying(level, descriptor.Key, map[string]bool{}) {
			return codecError(path, "validate %s: map key %q has non-string underlying type", descriptor.LanguageName, descriptor.Key)
		}
		value := reflect.ValueOf(carrier)
		if value.Kind() != reflect.Map {
			return codecError(path, "validate %s: expected map carrier, got %T", descriptor.LanguageName, carrier)
		}
		iter := value.MapRange()
		for iter.Next() {
			key := indirectReflect(iter.Key())
			if !key.IsValid() || key.Kind() != reflect.String {
				return codecError(path, "validate %s: map key carrier must be string", descriptor.LanguageName)
			}
			if err := r.validateCarrierByID(level, descriptor.Elem, iter.Value().Interface(), codecFieldPath(path, key.String()), seen); err != nil {
				return err
			}
		}
		return nil
	case types.TypeKindRecord:
		record, ok := carrier.(*types.Record)
		if !ok || record == nil {
			return codecError(path, "validate %s: expected record carrier, got %T", descriptor.LanguageName, carrier)
		}
		if record.TypeName() != descriptor.LanguageName {
			return codecError(path, "validate %s: record carrier has type %s", descriptor.LanguageName, record.TypeName())
		}
		if seen[record] {
			return nil
		}
		seen[record] = true
		fields := record.Fields()
		known := make(map[string]types.FieldDescriptor, len(descriptor.Fields))
		for _, field := range descriptor.Fields {
			known[field.GoName] = field
			fieldValue, present := fields[field.GoName]
			if !present {
				return codecError(codecFieldPath(path, field.GoName), "record field is missing")
			}
			if err := r.validateValueByID(level, field.TypeID, fieldValue, codecFieldPath(path, field.GoName), seen); err != nil {
				return err
			}
		}
		for name := range fields {
			if _, ok := known[name]; !ok {
				return codecError(codecFieldPath(path, name), "record field is not declared")
			}
		}
		return nil
	default:
		return codecError(path, "type descriptor %q has unsupported kind %q", id, descriptor.Kind)
	}
}

func validateBuiltinCarrier(typeName string, carrier any, path string) error {
	if typeName == types.TAny {
		return nil
	}
	if typeName == types.TNull {
		if carrier == nil {
			return nil
		}
		return codecError(path, "null requires a nil carrier, got %T", carrier)
	}
	if typeName == types.TError {
		return codecError(path, "error is outside JSON payload values")
	}
	expected, err := primitiveReflectType(typeName)
	if err != nil {
		return codecError(path, "%v", err)
	}
	if carrier == nil || reflect.TypeOf(carrier) != expected {
		return codecError(path, "%s requires carrier %s, got %T", typeName, expected, carrier)
	}
	return nil
}

func (r *Registry) isNullableTypeID(level capability.Level, id string) bool {
	if id == types.TAny || id == types.TNull {
		return true
	}
	descriptor, ok := r.collectionDescriptor(level, id)
	if ok && descriptor.Kind == types.TypeKindAlias {
		// A named slice, map or pointer type is nil like its underlying type.
		return r.isNullableTypeID(level, descriptor.Underlying)
	}
	return ok && (descriptor.Kind == types.TypeKindPointer || descriptor.Kind == types.TypeKindSlice || descriptor.Kind == types.TypeKindMap)
}

func (r *Registry) languageNameForTypeID(level capability.Level, id string) string {
	if isBuiltinTypeIDAt(level, id) {
		return id
	}
	if descriptor, ok := r.collectionDescriptor(level, id); ok {
		return descriptor.LanguageName
	}
	return id
}

// ImportGoValue converts a materialized Go value into the descriptor-backed
// runtime carrier. Record fields are matched by Go name, which keeps host out
// arguments independent from JSON tag spelling.
func (r *Registry) ImportGoValue(typeName string, value any) (types.Value, error) {
	return r.ImportGoValueAt(capability.V1, typeName, value)
}

// ImportGoValueAt 按语义级别导入（见 EncodeJSONValueAt）。
func (r *Registry) ImportGoValueAt(level capability.Level, typeName string, value any) (types.Value, error) {
	id, ok := r.resolveCodecType(level, typeName)
	if !ok {
		return types.Value{}, codecError("/", "type %q has no descriptor", typeName)
	}
	return r.importReflectByID(level, id, reflect.ValueOf(value), "/")
}

func (r *Registry) resolveCodecType(level capability.Level, name string) (string, bool) {
	if isBuiltinTypeIDAt(level, name) {
		return name, true
	}
	if id, ok := r.DescriptorID(name); ok {
		return id, true
	}
	if _, ok := r.genericCollectionDescriptor(level, name); ok {
		return name, true
	}
	return "", false
}

func (r *Registry) importReflectByID(level capability.Level, id string, value reflect.Value, path string) (types.Value, error) {
	if isBuiltinTypeIDAt(level, id) {
		return importBuiltinReflect(id, value, path)
	}
	descriptor, ok := r.collectionDescriptor(level, id)
	if !ok {
		return types.Value{}, codecError(path, "type descriptor %q is not defined", id)
	}
	switch descriptor.Kind {
	case types.TypeKindAlias:
		underlying, err := r.importReflectByID(level, descriptor.Underlying, value, path)
		if err != nil {
			return types.Value{}, err
		}
		return types.NewValue(descriptor.LanguageName, underlying.Go()), nil
	case types.TypeKindPointer:
		value, isNil := unwrapReflect(value)
		if isNil {
			return types.NewValue(descriptor.LanguageName, nil), nil
		}
		elem, err := r.importReflectByID(level, descriptor.Elem, value, path)
		if err != nil {
			return types.Value{}, err
		}
		return types.NewValue(descriptor.LanguageName, elem.Go()), nil
	case types.TypeKindSlice, types.TypeKindArray:
		value, isNil := unwrapReflect(value)
		if isNil {
			if descriptor.Kind == types.TypeKindArray {
				return types.Value{}, codecError(path, "import %s: null array", descriptor.LanguageName)
			}
			return types.NewValue(descriptor.LanguageName, nil), nil
		}
		if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
			return types.Value{}, codecError(path, "import %s: expected array, got %s", descriptor.LanguageName, value.Type())
		}
		if descriptor.Kind == types.TypeKindArray && int64(value.Len()) != descriptor.Length {
			return types.Value{}, codecError(path, "import %s: array length %d, want %d", descriptor.LanguageName, value.Len(), descriptor.Length)
		}
		items := make([]any, value.Len())
		for i := 0; i < value.Len(); i++ {
			item, err := r.importReflectByID(level, descriptor.Elem, value.Index(i), codecIndexPath(path, i))
			if err != nil {
				return types.Value{}, err
			}
			items[i] = item.Go()
		}
		return types.NewValue(descriptor.LanguageName, items), nil
	case types.TypeKindMap:
		value, isNil := unwrapReflect(value)
		if isNil {
			return types.NewValue(descriptor.LanguageName, nil), nil
		}
		if value.Kind() != reflect.Map {
			return types.Value{}, codecError(path, "import %s: expected map, got %s", descriptor.LanguageName, value.Type())
		}
		if !r.descriptorHasStringUnderlying(level, descriptor.Key, map[string]bool{}) {
			return types.Value{}, codecError(path, "import %s: map key %q has non-string underlying type", descriptor.LanguageName, descriptor.Key)
		}
		entries := make(map[string]any, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			key, isNil := unwrapReflect(iter.Key())
			if isNil || key.Kind() != reflect.String {
				return types.Value{}, codecError(path, "import %s: map key carrier must be string", descriptor.LanguageName)
			}
			name := key.String()
			item, err := r.importReflectByID(level, descriptor.Elem, iter.Value(), codecFieldPath(path, name))
			if err != nil {
				return types.Value{}, err
			}
			entries[name] = item.Go()
		}
		return types.NewValue(descriptor.LanguageName, entries), nil
	case types.TypeKindRecord:
		value, isNil := unwrapReflect(value)
		if isNil {
			return types.Value{}, codecError(path, "import %s: null record", descriptor.LanguageName)
		}
		if value.Kind() != reflect.Struct {
			return types.Value{}, codecError(path, "import %s: expected struct, got %s", descriptor.LanguageName, value.Type())
		}
		fields := make(map[string]types.Value, len(descriptor.Fields))
		aliases := make(map[string]string, len(descriptor.Fields))
		for _, field := range descriptor.Fields {
			reflected := value.FieldByName(field.GoName)
			if !reflected.IsValid() {
				return types.Value{}, codecError(codecFieldPath(path, field.GoName), "Go field is missing from %s", value.Type())
			}
			fieldValue, err := r.importReflectByID(level, field.TypeID, reflected, codecFieldPath(path, field.GoName))
			if err != nil {
				return types.Value{}, err
			}
			fields[field.GoName] = fieldValue
			if field.JSONName != "" && field.JSONName != "-" && field.JSONName != field.GoName {
				aliases[field.JSONName] = field.GoName
			}
		}
		return types.NewRecordWithAliases(descriptor.LanguageName, fields, aliases), nil
	default:
		return types.Value{}, codecError(path, "type descriptor %q has unsupported kind %q", id, descriptor.Kind)
	}
}

func importBuiltinReflect(typeName string, value reflect.Value, path string) (types.Value, error) {
	value, isNil := unwrapReflect(value)
	if isNil {
		if typeName == types.TAny || typeName == types.TNull {
			return types.NewValue(typeName, nil), nil
		}
		zero, ok := primitiveZero(typeName)
		if !ok {
			return types.Value{}, codecError(path, "type %q has no Go importer", typeName)
		}
		return zero, nil
	}
	if typeName == types.TAny {
		return types.NewValue(typeName, value.Interface()), nil
	}
	if typeName == types.TNull {
		return types.Value{}, codecError(path, "import null: got %s", value.Type())
	}
	target, err := primitiveReflectType(typeName)
	if err != nil {
		return types.Value{}, codecError(path, "%v", err)
	}
	if value.Type().AssignableTo(target) {
		return types.NewValue(typeName, value.Interface()), nil
	}
	if value.Type().ConvertibleTo(target) {
		return types.NewValue(typeName, value.Convert(target).Interface()), nil
	}
	return types.Value{}, codecError(path, "import %s: cannot convert %s", typeName, value.Type())
}

func unwrapReflect(value reflect.Value) (reflect.Value, bool) {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return reflect.Value{}, true
		}
		value = value.Elem()
	}
	return value, !value.IsValid()
}

func (r *Registry) decodeJSONByID(level capability.Level, id string, raw json.RawMessage, path string) (types.Value, error) {
	if isBuiltinTypeIDAt(level, id) {
		return decodeJSONBuiltin(level, id, raw, path)
	}
	descriptor, ok := r.collectionDescriptor(level, id)
	if !ok {
		return types.Value{}, codecError(path, "type descriptor %q is not defined", id)
	}
	switch descriptor.Kind {
	case types.TypeKindAlias:
		value, err := r.decodeJSONByID(level, descriptor.Underlying, raw, path)
		if err != nil {
			return types.Value{}, err
		}
		return types.NewValue(descriptor.LanguageName, value.Go()), nil
	case types.TypeKindPointer:
		if isJSONNull(raw) {
			return types.NewValue(descriptor.LanguageName, nil), nil
		}
		value, err := r.decodeJSONByID(level, descriptor.Elem, raw, path)
		if err != nil {
			return types.Value{}, err
		}
		if level == capability.V2 {
			return types.NewValue(descriptor.LanguageName, pointerCell(value.Go())), nil
		}
		return types.NewValue(descriptor.LanguageName, value.Go()), nil
	case types.TypeKindSlice:
		if isJSONNull(raw) {
			return types.NewValue(descriptor.LanguageName, nil), nil
		}
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return types.Value{}, decodeError(path, "decode %s: expected array: %v", descriptor.LanguageName, err)
		}
		values := make([]types.Value, len(items))
		for i, item := range items {
			value, err := r.decodeJSONByID(level, descriptor.Elem, item, codecIndexPath(path, i))
			if err != nil {
				return types.Value{}, err
			}
			values[i] = value
		}
		array, err := types.NewArrayAt(level, r.languageNameForTypeID(level, descriptor.Elem), values)
		if err != nil {
			return types.Value{}, decodeError(path, "decode %s: %v", descriptor.LanguageName, err)
		}
		return types.NewValue(descriptor.LanguageName, array.Go()), nil
	case types.TypeKindArray:
		var items []json.RawMessage
		if err := json.Unmarshal(raw, &items); err != nil {
			return types.Value{}, decodeError(path, "decode %s: expected array: %v", descriptor.LanguageName, err)
		}
		if int64(len(items)) != descriptor.Length {
			return types.Value{}, decodeError(path, "decode %s: array length %d, want %d", descriptor.LanguageName, len(items), descriptor.Length)
		}
		out := make([]any, len(items))
		for i, item := range items {
			value, err := r.decodeJSONByID(level, descriptor.Elem, item, codecIndexPath(path, i))
			if err != nil {
				return types.Value{}, err
			}
			out[i] = value.Go()
		}
		return types.NewValue(descriptor.LanguageName, out), nil
	case types.TypeKindMap:
		if isJSONNull(raw) {
			return types.NewValue(descriptor.LanguageName, nil), nil
		}
		if !r.descriptorHasStringUnderlying(level, descriptor.Key, map[string]bool{}) {
			return types.Value{}, decodeError(path, "decode %s: JSON map key %q has non-string underlying type", descriptor.LanguageName, descriptor.Key)
		}
		var entries map[string]json.RawMessage
		if err := json.Unmarshal(raw, &entries); err != nil {
			return types.Value{}, decodeError(path, "decode %s: expected object: %v", descriptor.LanguageName, err)
		}
		values := make(map[string]types.Value, len(entries))
		for key, item := range entries {
			value, err := r.decodeJSONByID(level, descriptor.Elem, item, codecFieldPath(path, key))
			if err != nil {
				return types.Value{}, err
			}
			values[key] = value
		}
		out := r.decodedMapCarrier(level, descriptor.Elem, values)
		return types.NewValue(descriptor.LanguageName, out), nil
	case types.TypeKindRecord:
		if isJSONNull(raw) {
			return r.zeroDescriptor(level, descriptor, path, map[string]bool{})
		}
		var fields map[string]json.RawMessage
		if err := json.Unmarshal(raw, &fields); err != nil {
			return types.Value{}, decodeError(path, "decode %s: expected object: %v", descriptor.LanguageName, err)
		}
		values := make(map[string]types.Value, len(descriptor.Fields))
		aliases := make(map[string]string, len(descriptor.Fields))
		for _, field := range descriptor.Fields {
			if field.JSONName == "-" {
				value, err := r.zeroByID(level, field.TypeID, codecFieldPath(path, field.GoName), map[string]bool{})
				if err != nil {
					return types.Value{}, err
				}
				values[field.GoName] = value
				continue
			}
			jsonName := field.JSONName
			if jsonName == "" {
				jsonName = field.GoName
			}
			fieldRaw, present := fields[jsonName]
			var value types.Value
			var err error
			if present {
				value, err = r.decodeJSONByID(level, field.TypeID, fieldRaw, codecFieldPath(path, jsonName))
			} else {
				value, err = r.zeroByID(level, field.TypeID, codecFieldPath(path, jsonName), map[string]bool{})
			}
			if err != nil {
				return types.Value{}, err
			}
			values[field.GoName] = value
			if jsonName != field.GoName {
				aliases[jsonName] = field.GoName
			}
		}
		return types.NewRecordWithAliases(descriptor.LanguageName, values, aliases), nil
	default:
		return types.Value{}, codecError(path, "type descriptor %q has unsupported kind %q", id, descriptor.Kind)
	}
}

func decodeJSONBuiltin(level capability.Level, typeName string, raw json.RawMessage, path string) (types.Value, error) {
	if typeName == types.TAny {
		if isJSONNull(raw) {
			return types.NewValue(types.TAny, nil), nil
		}
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		var value any
		if err := decoder.Decode(&value); err != nil {
			return types.Value{}, decodeError(path, "decode any: %v", err)
		}
		value, err := normalizeJSONAny(level, value, path)
		if err != nil {
			return types.Value{}, err
		}
		return types.NewValue(types.TAny, value), nil
	}
	if typeName == types.TNull {
		if !isJSONNull(raw) {
			return types.Value{}, decodeError(path, "decode null: got %s", strings.TrimSpace(string(raw)))
		}
		return types.NewValue(types.TNull, nil), nil
	}
	if typeName == types.TError {
		return types.Value{}, codecError(path, "error is outside JSON payload values")
	}
	if isJSONNull(raw) {
		value, ok := primitiveZero(typeName)
		if !ok {
			return types.Value{}, codecError(path, "type %q has no JSON decoder", typeName)
		}
		return value, nil
	}
	var target any
	switch typeName {
	case types.TString:
		target = new(string)
	case types.TBoolean:
		target = new(bool)
	case types.TInt8:
		target = new(int8)
	case types.TInt16:
		target = new(int16)
	case types.TInt32:
		target = new(int32)
	case types.TInt64:
		target = new(int64)
	case types.TInt:
		target = new(int)
	case types.TUint:
		target = new(uint)
	case types.TUint8:
		target = new(uint8)
	case types.TUint16:
		target = new(uint16)
	case types.TUint32:
		target = new(uint32)
	case types.TUint64:
		target = new(uint64)
	case types.TFloat32:
		target = new(float32)
	case types.TFloat64:
		target = new(float64)
	default:
		return types.Value{}, codecError(path, "type %q has no JSON decoder", typeName)
	}
	if err := json.Unmarshal(raw, target); err != nil {
		return types.Value{}, decodeError(path, "decode %s: %v", typeName, err)
	}
	return types.NewValue(typeName, reflect.ValueOf(target).Elem().Interface()), nil
}

// normalizeJSONAny 规整 any 槽位里解码出的 JSON 值。数字：v1 整数解成 int64（放不下再 uint64）、带小数或指数
// 的解成 float64；v2 与 encoding/json 解码进 any 一致，一律是 float64（超过 2^53 的整数丢精度，
// 需要精确值的字段声明成 int64 或字符串）。
func normalizeJSONAny(level capability.Level, value any, path string) (any, error) {
	switch current := value.(type) {
	case json.Number:
		raw := current.String()
		if level == capability.V2 {
			decoded, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return nil, decodeError(path, "decode any number %q: %v", raw, err)
			}
			return decoded, nil
		}
		if strings.ContainsAny(raw, ".eE") {
			decoded, err := strconv.ParseFloat(raw, 64)
			if err != nil {
				return nil, decodeError(path, "decode any number %q: %v", raw, err)
			}
			return decoded, nil
		}
		if decoded, err := strconv.ParseInt(raw, 10, 64); err == nil {
			return decoded, nil
		}
		if decoded, err := strconv.ParseUint(raw, 10, 64); err == nil {
			return decoded, nil
		}
		return nil, decodeError(path, "decode any integer %q exceeds int64 and uint64", raw)
	case []any:
		out := make([]any, len(current))
		for i, item := range current {
			decoded, err := normalizeJSONAny(level, item, codecIndexPath(path, i))
			if err != nil {
				return nil, err
			}
			out[i] = decoded
		}
		return out, nil
	case map[string]any:
		out := make(map[string]any, len(current))
		for key, item := range current {
			decoded, err := normalizeJSONAny(level, item, codecFieldPath(path, key))
			if err != nil {
				return nil, err
			}
			out[key] = decoded
		}
		return out, nil
	default:
		return value, nil
	}
}

// active 是正在编码的结构体、[]any、map[string]any（当前路径上的祖先）。它们经引用成环时返回错误，与
// encoding/json 对环的处理一致，而不是无限递归。
func (r *Registry) encodeCarrierByID(level capability.Level, id string, carrier any, path string, active map[any]bool) (any, error) {
	if isBuiltinTypeIDAt(level, id) {
		if id == types.TError {
			return nil, codecError(path, "error is outside JSON payload values")
		}
		if id == types.TAny {
			return r.encodeAnyCarrier(level, carrier, path, active)
		}
		return carrier, nil
	}
	descriptor, ok := r.collectionDescriptor(level, id)
	if !ok {
		return nil, codecError(path, "type descriptor %q is not defined", id)
	}
	switch descriptor.Kind {
	case types.TypeKindAlias:
		return r.encodeCarrierByID(level, descriptor.Underlying, carrier, path, active)
	case types.TypeKindPointer:
		if carrier == nil {
			return nil, nil
		}
		if _, ok := carrier.(*types.Record); !ok {
			carrier = indirectCarrier(carrier)
		}
		if carrier == nil {
			return nil, nil
		}
		return r.encodeCarrierByID(level, descriptor.Elem, carrier, path, active)
	case types.TypeKindSlice, types.TypeKindArray:
		carrier = indirectCarrier(carrier)
		if carrier == nil {
			return nil, nil
		}
		value := reflect.ValueOf(carrier)
		if value.Kind() != reflect.Slice && value.Kind() != reflect.Array {
			return nil, codecError(path, "encode %s: expected array carrier, got %T", descriptor.LanguageName, carrier)
		}
		if value.Kind() == reflect.Slice && value.IsNil() {
			// A nil slice encodes as null, as encoding/json does.
			return nil, nil
		}
		if descriptor.Kind == types.TypeKindArray && int64(value.Len()) != descriptor.Length {
			return nil, codecError(path, "encode %s: array length %d, want %d", descriptor.LanguageName, value.Len(), descriptor.Length)
		}
		out := make([]any, value.Len())
		for i := 0; i < value.Len(); i++ {
			item, err := r.encodeCarrierByID(level, descriptor.Elem, value.Index(i).Interface(), codecIndexPath(path, i), active)
			if err != nil {
				return nil, err
			}
			out[i] = item
		}
		return out, nil
	case types.TypeKindMap:
		carrier = indirectCarrier(carrier)
		if carrier == nil {
			return nil, nil
		}
		if !r.descriptorHasStringUnderlying(level, descriptor.Key, map[string]bool{}) {
			return nil, codecError(path, "encode %s: JSON map key %q has non-string underlying type", descriptor.LanguageName, descriptor.Key)
		}
		value := reflect.ValueOf(carrier)
		if value.Kind() != reflect.Map {
			return nil, codecError(path, "encode %s: expected map carrier, got %T", descriptor.LanguageName, carrier)
		}
		if value.IsNil() {
			return nil, nil
		}
		out := make(map[string]any, value.Len())
		iter := value.MapRange()
		for iter.Next() {
			key := indirectReflect(iter.Key())
			if key.Kind() != reflect.String {
				return nil, codecError(path, "encode %s: map key carrier %s is not string", descriptor.LanguageName, key.Type())
			}
			name := key.String()
			item, err := r.encodeCarrierByID(level, descriptor.Elem, iter.Value().Interface(), codecFieldPath(path, name), active)
			if err != nil {
				return nil, err
			}
			out[name] = item
		}
		return out, nil
	case types.TypeKindRecord:
		record, ok := carrier.(*types.Record)
		if !ok {
			if value, valueOK := carrier.(types.Record); valueOK {
				record = &value
				ok = true
			}
		}
		if !ok {
			return nil, codecError(path, "encode %s: expected record carrier, got %T", descriptor.LanguageName, carrier)
		}
		if active[record] {
			return nil, codecError(path, "encode %s: encountered a cycle", descriptor.LanguageName)
		}
		active[record] = true
		defer delete(active, record)
		out := make(map[string]any, len(descriptor.Fields))
		for _, field := range descriptor.Fields {
			if field.JSONName == "-" {
				continue
			}
			value, present := record.Field(field.GoName)
			if !present {
				return nil, codecError(codecFieldPath(path, field.GoName), "record field is missing")
			}
			if field.OmitEmpty && isEmptyJSONValue(value.Go()) {
				continue
			}
			name := field.JSONName
			if name == "" {
				name = field.GoName
			}
			encoded, err := r.encodeCarrierByID(level, field.TypeID, value.Go(), codecFieldPath(path, name), active)
			if err != nil {
				return nil, err
			}
			out[name] = encoded
		}
		return out, nil
	default:
		return nil, codecError(path, "type descriptor %q has unsupported kind %q", id, descriptor.Kind)
	}
}

// encodeAnyCarrier encodes the dynamic value an any holds. A record carries
// its own type name and encodes through its descriptor, wherever it sits
// inside the arrays and maps of the value.
// anySliceKey 与 anyMapKey 标识 active 里的 []any、map[string]any：切片按数据地址与长度，map 按地址。
type anySliceKey struct {
	data uintptr
	len  int
}

type anyMapKey uintptr

func (r *Registry) encodeAnyCarrier(level capability.Level, carrier any, path string, active map[any]bool) (any, error) {
	switch current := carrier.(type) {
	case types.Value:
		// v2 的 any 槽位装箱（types.BoxAny）：编码装箱值的载体，两个级别的 JSON 相同。
		// v1 的槽位里没有 Value，保持原来的行为。
		if level == capability.V2 {
			return r.encodeAnyCarrier(level, current.Go(), path, active)
		}
	case *types.Record:
		id, ok := r.resolveCodecType(level, current.TypeName())
		if !ok {
			return nil, codecError(path, "record type %q has no JSON descriptor", current.TypeName())
		}
		return r.encodeCarrierByID(level, id, current, path, active)
	case []any:
		if current == nil {
			return nil, nil
		}
		key := anySliceKey{reflect.ValueOf(current).Pointer(), len(current)}
		if active[key] {
			return nil, codecError(path, "encode []any: encountered a cycle")
		}
		active[key] = true
		defer delete(active, key)
		out := make([]any, len(current))
		for i, item := range current {
			encoded, err := r.encodeAnyCarrier(level, item, codecIndexPath(path, i), active)
			if err != nil {
				return nil, err
			}
			out[i] = encoded
		}
		return out, nil
	case map[string]any:
		if current == nil {
			return nil, nil
		}
		key := anyMapKey(reflect.ValueOf(current).Pointer())
		if active[key] {
			return nil, codecError(path, "encode map[string]any: encountered a cycle")
		}
		active[key] = true
		defer delete(active, key)
		out := make(map[string]any, len(current))
		for key, item := range current {
			encoded, err := r.encodeAnyCarrier(level, item, codecFieldPath(path, key), active)
			if err != nil {
				return nil, err
			}
			out[key] = encoded
		}
		return out, nil
	}
	return carrier, nil
}

func (r *Registry) descriptorHasStringUnderlying(level capability.Level, id string, visiting map[string]bool) bool {
	if id == types.TString {
		return true
	}
	if visiting[id] {
		return false
	}
	descriptor, ok := r.Descriptor(id)
	if !ok || descriptor.Kind != types.TypeKindAlias {
		return false
	}
	visiting[id] = true
	return r.descriptorHasStringUnderlying(level, descriptor.Underlying, visiting)
}

func (r *Registry) collectionDescriptor(level capability.Level, id string) (types.TypeDescriptor, bool) {
	if descriptor, ok := r.Descriptor(id); ok {
		return descriptor, true
	}
	return r.genericCollectionDescriptor(level, id)
}

func (r *Registry) genericCollectionDescriptor(level capability.Level, typeName string) (types.TypeDescriptor, bool) {
	if elemName, ok := splitGenericArrayType(typeName); ok {
		elemID, resolved := r.resolveCodecType(level, elemName)
		if !resolved {
			return types.TypeDescriptor{}, false
		}
		return types.TypeDescriptor{
			ID: typeName, LanguageName: typeName, Kind: types.TypeKindSlice, Elem: elemID,
		}, true
	}
	keyName, elemName, ok := splitGenericMapType(typeName)
	if !ok {
		return types.TypeDescriptor{}, false
	}
	keyID, keyResolved := r.resolveCodecType(level, keyName)
	elemID, elemResolved := r.resolveCodecType(level, elemName)
	if !keyResolved || !elemResolved || !r.descriptorHasStringUnderlying(level, keyID, map[string]bool{}) {
		return types.TypeDescriptor{}, false
	}
	return types.TypeDescriptor{
		ID: typeName, LanguageName: typeName, Kind: types.TypeKindMap, Key: keyID, Elem: elemID,
	}, true
}

func splitGenericArrayType(typeName string) (string, bool) {
	const prefix = "array<"
	if !strings.HasPrefix(typeName, prefix) || !strings.HasSuffix(typeName, ">") {
		return "", false
	}
	elem := typeName[len(prefix) : len(typeName)-1]
	return elem, elem != ""
}

func splitGenericMapType(typeName string) (string, string, bool) {
	const prefix = "map<"
	if !strings.HasPrefix(typeName, prefix) || !strings.HasSuffix(typeName, ">") {
		return "", "", false
	}
	body := typeName[len(prefix) : len(typeName)-1]
	depth := 0
	for i, char := range body {
		switch char {
		case '<':
			depth++
		case '>':
			depth--
			if depth < 0 {
				return "", "", false
			}
		case ',':
			if depth == 0 && i > 0 && i < len(body)-1 {
				return body[:i], body[i+1:], true
			}
		}
	}
	return "", "", false
}

func (r *Registry) decodedMapCarrier(level capability.Level, elemID string, values map[string]types.Value) any {
	elemType, err := primitiveReflectType(elemID)
	if err != nil || elemID == types.TAny {
		out := make(map[string]any, len(values))
		for key, value := range values {
			out[key] = value.Go()
		}
		return out
	}
	out := reflect.MakeMapWithSize(reflect.MapOf(reflect.TypeOf(""), elemType), len(values))
	for key, value := range values {
		out.SetMapIndex(reflect.ValueOf(key), reflect.ValueOf(value.Go()))
	}
	return out.Interface()
}

func indirectCarrier(carrier any) any {
	if carrier == nil {
		return nil
	}
	value := reflect.ValueOf(carrier)
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return nil
		}
		value = value.Elem()
	}
	if !value.IsValid() {
		return nil
	}
	return value.Interface()
}

func indirectReflect(value reflect.Value) reflect.Value {
	for value.IsValid() && (value.Kind() == reflect.Pointer || value.Kind() == reflect.Interface) {
		if value.IsNil() {
			return value
		}
		value = value.Elem()
	}
	return value
}

func isEmptyJSONValue(carrier any) bool {
	if carrier == nil {
		return true
	}
	value := reflect.ValueOf(carrier)
	return value.IsValid() && value.IsZero()
}

func isJSONNull(raw json.RawMessage) bool {
	return bytes.Equal(bytes.TrimSpace(raw), []byte("null"))
}

func codecFieldPath(path, field string) string {
	field = strings.ReplaceAll(strings.ReplaceAll(field, "~", "~0"), "/", "~1")
	if path == "/" {
		return "/" + field
	}
	return path + "/" + field
}

func codecIndexPath(path string, index int) string {
	return codecFieldPath(path, fmt.Sprint(index))
}

// pointerCell 把解码出的指向值放进一个新的指针单元；结构体（*types.Record）本身就是共享的
// 单元，原样返回。
func pointerCell(carrier any) any {
	if carrier == nil {
		return nil
	}
	if _, ok := carrier.(*types.Record); ok {
		return carrier
	}
	cell := reflect.New(reflect.TypeOf(carrier))
	cell.Elem().Set(reflect.ValueOf(carrier))
	return cell.Interface()
}

func codecError(path, format string, args ...any) error {
	return werr.Newf(werr.CodeType, format, args...).WithPath(path)
}

// decodeError 是 JSON 载荷按声明类型解码失败：E_TYPE，Cause 为 errors.ErrPayloadDecode。
func decodeError(path, format string, args ...any) error {
	err := werr.Newf(werr.CodeType, format, args...).WithPath(path)
	err.Cause = werr.ErrPayloadDecode
	return err
}
