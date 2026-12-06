package registry

import (
	"context"
	"reflect"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

type hostStatus string

type hostNames []string

type hostPriority int

const hostPkg = "github.com/donutnomad/wlang/registry."

func namedGraph() map[string]types.TypeDescriptor {
	return map[string]types.TypeDescriptor{
		hostPkg + "hostStatus":   {ID: hostPkg + "hostStatus", LanguageName: "t.Status", Kind: types.TypeKindAlias, Underlying: "string"},
		hostPkg + "hostPriority": {ID: hostPkg + "hostPriority", LanguageName: "t.Priority", Kind: types.TypeKindAlias, Underlying: "int"},
		hostPkg + "hostNames":    {ID: hostPkg + "hostNames", LanguageName: "t.Names", Kind: types.TypeKindAlias, Underlying: "[]string"},
		"t.Alias":                {ID: "t.Alias", LanguageName: "t.Alias", Kind: types.TypeKindAlias, Underlying: hostPkg + "hostNames"},
		"[]string":               {ID: "[]string", LanguageName: "array<string>", Kind: types.TypeKindSlice, Elem: "string"},
		"t.Box": {ID: "t.Box", LanguageName: "t.Box", Kind: types.TypeKindRecord, Fields: []types.FieldDescriptor{
			{GoName: "S", JSONName: "s", TypeID: hostPkg + "hostStatus"},
			{GoName: "N", JSONName: "n", TypeID: hostPkg + "hostNames"},
			{GoName: "P", JSONName: "p", TypeID: "[]string"},
		}},
	}
}

func namedRegistry(t *testing.T) *Registry {
	t.Helper()
	r := New()
	if err := r.BindDescriptorsAt(capability.V2, namedGraph()); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestUnderlyingAt(t *testing.T) {
	r := namedRegistry(t)
	for name, want := range map[string]string{
		"t.Status":             "string",
		"t.Priority":           "int",
		"t.Names":              "array<string>",
		"t.Alias":              "array<string>", // alias 的 alias 一路展开
		hostPkg + "hostStatus": "string",
	} {
		got, ok := r.UnderlyingAt(capability.V2, name)
		if !ok || got != want {
			t.Errorf("UnderlyingAt(v2, %s) = %q, %v; want %q", name, got, ok, want)
		}
		if again, _ := r.UnderlyingAt(capability.V2, name); again != want {
			t.Errorf("cached UnderlyingAt(v2, %s) = %q", name, again)
		}
	}
	// 不是 alias：内建类型、record、slice 的 descriptor 与未登记的名字。
	for _, name := range []string{"string", "int", "t.Box", "array<string>", "[]string", "t.Unknown"} {
		if got, ok := r.UnderlyingAt(capability.V2, name); ok {
			t.Errorf("UnderlyingAt(v2, %s) = %q, want no underlying", name, got)
		}
	}
	// v1 没有 int 类型：底层是 int 的具名类型在 v1 下查不到底层类型。
	if got, ok := r.UnderlyingAt(capability.V1, "t.Priority"); ok {
		t.Errorf("UnderlyingAt(v1, t.Priority) = %q, want none", got)
	}
	if got, ok := r.UnderlyingAt(capability.V1, "t.Status"); !ok || got != "string" {
		t.Errorf("UnderlyingAt(v1, t.Status) = %q, %v", got, ok)
	}
}

// 没命中的查询不缓存：alias 之后才绑定时能查到。
func TestUnderlyingAtSeesLaterBindings(t *testing.T) {
	r := New()
	if _, ok := r.UnderlyingAt(capability.V2, "t.Status"); ok {
		t.Fatal("unbound name has an underlying type")
	}
	if err := r.BindDescriptorsAt(capability.V2, namedGraph()); err != nil {
		t.Fatal(err)
	}
	if got, ok := r.UnderlyingAt(capability.V2, "t.Status"); !ok || got != "string" {
		t.Fatalf("got %q, %v", got, ok)
	}
}

// 宿主返回具名类型：v2 带 descriptor 的语言类型名、载体是底层类型；v1 仍是 ID 作类型名、载体是 Go 的具名值（冻结）。
func TestHostResultNamedTypesByLevel(t *testing.T) {
	r := namedRegistry(t)
	err := r.BindGoPackage("h", PackageSpec{Functions: []FuncSpec{
		{GoName: "Status", Impl: func() hostStatus { return "ok" }},
		{GoName: "Prio", Impl: func() hostPriority { return 4 }},
		{GoName: "Names", Impl: func() hostNames { return hostNames{"a"} }},
		{GoName: "Pair", Impl: func() (hostStatus, int) { return "p", 1 }},
		{GoName: "Plain", Impl: func() string { return "plain" }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	pkg := types.NewValue("__pkg__", struct{ Name string }{"h"})
	ctx := context.Background()
	for _, tc := range []struct {
		op        string
		v2Name    string
		v2Carrier any
		v1Name    string
		v1Carrier any
	}{
		{"Status", "t.Status", "ok", hostPkg + "hostStatus", hostStatus("ok")},
		{"Prio", "t.Priority", 4, hostPkg + "hostPriority", hostPriority(4)},
		{"Names", "t.Names", []string{"a"}, hostPkg + "hostNames", hostNames{"a"}},
	} {
		v2, err := r.InvokeAt(ctx, capability.V2, tc.op, pkg, nil, "")
		if err != nil || v2.TypeName() != tc.v2Name || !sameCarrier(v2.Go(), tc.v2Carrier) {
			t.Errorf("v2 %s = %s %#v, %v", tc.op, v2.TypeName(), v2.Go(), err)
		}
		v1, err := r.Invoke(ctx, tc.op, pkg, nil, "")
		if err != nil || v1.TypeName() != tc.v1Name || !sameCarrier(v1.Go(), tc.v1Carrier) {
			t.Errorf("v1 %s = %s %#v, %v", tc.op, v1.TypeName(), v1.Go(), err)
		}
	}
	pair, err := r.InvokeAt(ctx, capability.V2, "Pair", pkg, nil, "")
	if err != nil || pair.TypeName() != "tuple<t.Status,int>" {
		t.Errorf("v2 Pair = %s, %v", pair.TypeName(), err)
	}
	plain, _ := r.InvokeAt(ctx, capability.V2, "Plain", pkg, nil, "")
	if plain.TypeName() != types.TString {
		t.Errorf("plain string result = %s", plain.TypeName())
	}
}

func sameCarrier(a, b any) bool { return reflect.DeepEqual(a, b) }

// 具名值传给宿主参数：载体是底层类型的值，宿主的 Go 参数类型（具名或底层）直接接收。
func TestHostParamUnwrapsNamedValues(t *testing.T) {
	r := namedRegistry(t)
	err := r.BindGoPackage("h", PackageSpec{Functions: []FuncSpec{
		{GoName: "Upper", Impl: func(s string) string { return s + "!" }},
		{GoName: "Typed", Impl: func(s hostStatus) string { return string(s) + "?" }},
		{GoName: "Count", Impl: func(n hostNames) int { return len(n) }},
		{GoName: "Plain", Impl: func(xs []string) int { return len(xs) }},
		{GoName: "Prio", Impl: func(p hostPriority) int { return int(p) * 2 }},
	}})
	if err != nil {
		t.Fatal(err)
	}
	pkg := types.NewValue("__pkg__", struct{ Name string }{"h"})
	ctx := context.Background()
	status := types.NewValue("t.Status", "a")
	names := types.NewValue("t.Names", []string{"x", "y"})
	prio := types.NewValue("t.Priority", 3)
	for _, tc := range []struct {
		op   string
		arg  types.Value
		want any
	}{
		{"Upper", status, "a!"}, {"Typed", status, "a?"}, {"Count", names, 2}, {"Plain", names, 2}, {"Prio", prio, 6},
	} {
		got, err := r.InvokeAt(ctx, capability.V2, tc.op, pkg, []types.Value{tc.arg}, "")
		if err != nil || got.Go() != tc.want {
			t.Errorf("%s(%s) = %#v, %v; want %#v", tc.op, tc.arg.TypeName(), got.Go(), err, tc.want)
		}
	}
}

// 校验：v2 的具名基础类型与底层类型之间没有隐式赋值；具名 slice、map 与底层类型之间可以；v1 全部放行（冻结）。
func TestValidateNamedAssignabilityByLevel(t *testing.T) {
	r := namedRegistry(t)
	check := func(level capability.Level, typeName string, v types.Value) error {
		return r.ValidateValueAt(level, typeName, v, "/")
	}
	plainString := types.NewValue(types.TString, "x")
	named := types.NewValue("t.Status", "x")
	unnamedSlice := types.NewValue("array<string>", []string{"x"})
	namedSlice := types.NewValue("t.Names", []string{"x"})
	for _, tc := range []struct {
		name     string
		level    capability.Level
		typeName string
		value    types.Value
		ok       bool
	}{
		{"v1 string into Status", capability.V1, "t.Status", plainString, true},
		{"v2 string into Status", capability.V2, "t.Status", plainString, false},
		{"v2 Status into Status", capability.V2, "t.Status", named, true},
		{"v1 []string into Names", capability.V1, "t.Names", unnamedSlice, true},
		{"v2 []string into Names", capability.V2, "t.Names", unnamedSlice, true},
		{"v2 Names into []string", capability.V2, "array<string>", namedSlice, true},
		{"v1 Names into []string", capability.V1, "array<string>", namedSlice, false},
		{"v2 Status into Names", capability.V2, "t.Names", named, false},
	} {
		err := check(tc.level, tc.typeName, tc.value)
		if (err == nil) != tc.ok {
			t.Errorf("%s: err = %v, want ok=%v", tc.name, err, tc.ok)
		}
	}
}

// 同一个 Registry 先绑过 v2 的类型图（带 int 字段）时，v1 的零值不出现 int 字段。
func TestZeroByIDDoesNotLeakV2Primitives(t *testing.T) {
	r := New()
	graph := map[string]types.TypeDescriptor{
		"p.Box": {ID: "p.Box", LanguageName: "p.Box", Kind: types.TypeKindRecord, Fields: []types.FieldDescriptor{
			{GoName: "N", JSONName: "n", TypeID: "int"},
		}},
	}
	if err := r.BindDescriptorsAt(capability.V2, graph); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ZeroValueAt(capability.V2, "p.Box", ""); err != nil {
		t.Fatalf("v2 zero: %v", err)
	}
	if _, err := r.ZeroValueAt(capability.V1, "p.Box", ""); err == nil {
		t.Fatal("v1 zero value of a record with an int field must fail, as on a registry that never saw v2")
	}
}
