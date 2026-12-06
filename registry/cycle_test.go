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

// 环检测不误报：共享底层数组的不同前缀与后缀、祖先里包含自己较短前缀的切片、空切片、
// 零长度 map、同一子容器出现在兄弟位置，都能正常编码；后缀成环仍报错。
func TestAnyContainerCycleDetectionHasNoFalsePositives(t *testing.T) {
	r := New()
	encode := func(v any) (string, error) {
		raw, err := r.EncodeJSONValue(types.NewValue("array<any>", v))
		return string(raw), err
	}
	base := []any{int64(1), int64(2), int64(3), int64(4)}
	if got, err := encode([]any{base[:2], base[2:], base[:2]}); err != nil || got != `[[1,2],[3,4],[1,2]]` {
		t.Fatalf("prefix and suffix of one array = %s, %v", got, err)
	}
	anc := make([]any, 3)
	anc[0] = int64(1)
	anc[1] = anc[:1]
	if got, err := encode(anc[:2]); err != nil || got != `[1,[1]]` {
		t.Fatalf("ancestor containing its own shorter prefix = %s, %v", got, err)
	}
	if got, err := encode([]any{[]any{}, []any{}, map[string]any{}, map[string]any{}}); err != nil || got != `[[],[],{},{}]` {
		t.Fatalf("empty containers = %s, %v", got, err)
	}
	sub := map[string]any{"k": int64(1)}
	if got, err := encode([]any{sub, sub, map[string]any{"a": sub, "b": sub}}); err != nil || got != `[{"k":1},{"k":1},{"a":{"k":1},"b":{"k":1}}]` {
		t.Fatalf("one sub-container in sibling positions = %s, %v", got, err)
	}
	// 后缀成环：a[1] 是 a[1:2]，它的第 0 个元素又是它自己。
	a := []any{int64(0), nil}
	a[1] = a[1:2]
	if _, err := encode(a); err == nil || !strings.Contains(err.Error(), "encountered a cycle") {
		t.Fatalf("suffix cycle: %v", err)
	}
}
