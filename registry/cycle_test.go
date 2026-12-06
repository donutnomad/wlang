package registry

import (
	"strings"
	"testing"

	"github.com/donutnomad/wlang/types"
)

// 经指针自环的结构体：校验只看一次（合法，Go 允许经指针成环），编码返回 "encountered a cycle"
// 错误（encoding/json 同样拒绝环），都不再无限递归打崩进程。共享同一指针的无环结构正常编码。
func TestSelfReferencingRecordValidatesAndFailsToEncode(t *testing.T) {
	r := New()
	if err := r.BindDescriptors(map[string]types.TypeDescriptor{
		"p.Node": {ID: "p.Node", LanguageName: "p.Node", Kind: types.TypeKindRecord, Fields: []types.FieldDescriptor{
			{GoName: "Name", JSONName: "name", TypeID: "string"},
			{GoName: "Next", JSONName: "next", TypeID: "*p.Node"},
		}},
		"*p.Node": {ID: "*p.Node", LanguageName: "*p.Node", Kind: types.TypeKindPointer, Elem: "p.Node"},
		"p.Pair": {ID: "p.Pair", LanguageName: "p.Pair", Kind: types.TypeKindRecord, Fields: []types.FieldDescriptor{
			{GoName: "A", JSONName: "a", TypeID: "*p.Node"},
			{GoName: "B", JSONName: "b", TypeID: "*p.Node"},
		}},
	}); err != nil {
		t.Fatal(err)
	}
	null, _ := types.NewNull()
	node := types.NewRecord("p.Node", map[string]types.Value{
		"Name": types.NewValue(types.TString, "a"),
		"Next": types.NewValue("*p.Node", nil),
	})
	rec := node.Go().(*types.Record)
	ptr := types.NewValue("*p.Node", rec)
	rec.SetField("Next", ptr)
	if err := r.ValidateValue("*p.Node", ptr, "/"); err != nil {
		t.Fatalf("validate self loop: %v", err)
	}
	if _, err := r.EncodeJSONValue(ptr); err == nil || !strings.Contains(err.Error(), "encountered a cycle") {
		t.Fatalf("encode self loop: %v", err)
	}

	leaf := types.NewRecord("p.Node", map[string]types.Value{"Name": types.NewValue(types.TString, "x"), "Next": null})
	shared := types.NewValue("*p.Node", leaf.Go())
	pair := types.NewRecord("p.Pair", map[string]types.Value{"A": shared, "B": shared})
	raw, err := r.EncodeJSONValue(pair)
	if err != nil || string(raw) != `{"a":{"name":"x","next":null},"b":{"name":"x","next":null}}` {
		t.Fatalf("encode shared pointer = %s, %v", raw, err)
	}
}

// []any、map[string]any 经引用包含自己时，编码与结构体成环相同：返回 E_TYPE 风格的 cycle 错误，
// 而不是无限递归；共享同一个子容器的无环结构照常编码。
func TestSelfContainingAnyContainersFailToEncode(t *testing.T) {
	r := New()
	xs := []any{int64(1)}
	xs[0] = xs
	if _, err := r.EncodeJSONValue(types.NewValue("array<any>", xs)); err == nil || !strings.Contains(err.Error(), "encountered a cycle") {
		t.Fatalf("encode self-containing []any: %v", err)
	}
	m := map[string]any{}
	m["self"] = m
	if _, err := r.EncodeJSONValue(types.NewValue("map<string,any>", m)); err == nil || !strings.Contains(err.Error(), "encountered a cycle") {
		t.Fatalf("encode self-containing map: %v", err)
	}
	// 间接成环：map -> []any -> map。
	inner := []any{nil}
	outer := map[string]any{"list": inner}
	inner[0] = outer
	if _, err := r.EncodeJSONValue(types.NewValue("map<string,any>", outer)); err == nil || !strings.Contains(err.Error(), "encountered a cycle") {
		t.Fatalf("encode indirect cycle: %v", err)
	}
	shared := []any{int64(1), "a"}
	raw, err := r.EncodeJSONValue(types.NewValue("array<any>", []any{shared, shared, map[string]any{"k": shared}}))
	if err != nil || string(raw) != `[[1,"a"],[1,"a"],{"k":[1,"a"]}]` {
		t.Fatalf("encode shared container = %s, %v", raw, err)
	}
}
