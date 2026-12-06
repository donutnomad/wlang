package types

import (
	"reflect"
	"testing"
)

func TestBoxAny(t *testing.T) {
	if BoxAny(NewValue(TNull, nil)) != nil || BoxAny(NewValue(TAny, nil)) != nil || BoxAny(NewValue(TError, nil)) != nil {
		t.Fatal("untyped nil must stay a bare nil")
	}
	if got := BoxAny(NewValue("*int", nil)); got != NewValue("*int", nil) {
		t.Fatalf("typed nil pointer must be boxed, got %#v", got)
	}
	if got := BoxAny(NewValue(TAny, "raw")); got != "raw" {
		t.Fatalf("a value without dynamic type stays bare, got %#v", got)
	}
	named := NewValue("p.Status", "a")
	if got := BoxAny(named); got != named {
		t.Fatalf("named value must be boxed as is, got %#v", got)
	}
}

func TestNewArrayAtBoxesAnyOnlyAtV2(t *testing.T) {
	elems := []Value{NewValue("p.Status", "a"), NewValue(TInt64, int64(2))}
	v1, err := NewArrayAt("wflang/v1", TAny, elems)
	if err != nil {
		t.Fatal(err)
	}
	if got := v1.Go().([]any); got[0] != "a" || got[1] != int64(2) {
		t.Fatalf("v1 carriers must stay bare: %#v", got)
	}
	v2, err := NewArrayAt("wflang/v2", TAny, elems)
	if err != nil {
		t.Fatal(err)
	}
	if got := v2.Go().([]any); got[0] != elems[0] || got[1] != elems[1] {
		t.Fatalf("v2 carriers must be boxed: %#v", got)
	}
}

func TestUnboxRestoresV1Shape(t *testing.T) {
	inner := NewValue("array<any>", []any{NewValue(TInt64, int64(1)), NewValue("p.Status", "a")})
	m := NewValue("map<string,any>", map[string]any{
		"xs": inner,
		"n":  NewValue(TString, "s"),
		"z":  nil,
	})
	got := Unbox(m).(map[string]any)
	want := map[string]any{"xs": []any{int64(1), "a"}, "n": "s", "z": nil}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Unbox = %#v, want %#v", got, want)
	}
	// 原容器不被改写。
	if _, ok := m.Go().(map[string]any)["n"].(Value); !ok {
		t.Fatal("Unbox modified its input")
	}
}

func TestUnboxKeepsAliasWhenNothingIsBoxed(t *testing.T) {
	items := []any{int64(1), map[string]any{"k": "v"}}
	got := Unbox(NewValue("array<any>", items)).([]any)
	if &got[0] != &items[0] {
		t.Fatal("Unbox copied a carrier without boxed elements")
	}
	typed := []string{"a"}
	if got := Unbox(NewValue("array<string>", typed)).([]string); &got[0] != &typed[0] {
		t.Fatal("typed slice must be returned as is")
	}
}

func TestUnboxRecordFieldsAndCycles(t *testing.T) {
	rec := NewRecord("p.Doc", map[string]Value{
		"Meta": NewValue(TAny, []any{NewValue(TInt64, int64(1))}),
		"N":    NewValue(TInt64, int64(2)),
	})
	got := Unbox(rec).(*Record)
	meta, _ := got.Field("Meta")
	if !reflect.DeepEqual(meta.Go(), []any{int64(1)}) || meta.TypeName() != TAny {
		t.Fatalf("unboxed record field = %s %#v", meta.TypeName(), meta.Go())
	}
	if orig, _ := rec.Go().(*Record).Field("Meta"); !reflect.DeepEqual(orig.Go(), []any{NewValue(TInt64, int64(1))}) {
		t.Fatal("Unbox modified the record")
	}
	loop := map[string]any{}
	loop["self"] = NewValue("map<string,any>", loop)
	loop["n"] = NewValue(TInt64, int64(1))
	out := Unbox(NewValue("map<string,any>", loop)).(map[string]any)
	if out["n"] != int64(1) {
		t.Fatalf("cyclic map: %#v", out["n"])
	}
}

type namedAnys []any

func TestUnboxOtherShapes(t *testing.T) {
	one := NewValue(TInt64, int64(1))
	cases := []struct {
		name     string
		in, want any
	}{
		{"map[int64]any", map[int64]any{7: one}, map[int64]any{7: int64(1)}},
		{"map[string][]any", map[string][]any{"a": {one}}, map[string][]any{"a": {int64(1)}}},
		{"[][]any", [][]any{{one}, nil}, [][]any{{int64(1)}, nil}},
		{"named []any", namedAnys{one}, namedAnys{int64(1)}},
		{"map[int]map[string]any", map[int]map[string]any{1: {"k": one}}, map[int]map[string]any{1: {"k": int64(1)}}},
		{"nil elem", map[int64]any{1: nil}, map[int64]any{1: nil}},
	}
	for _, tc := range cases {
		got := UnboxCarrier(tc.in)
		if !reflect.DeepEqual(got, tc.want) || reflect.TypeOf(got) != reflect.TypeOf(tc.want) {
			t.Errorf("%s: got %#v, want %#v", tc.name, got, tc.want)
		}
	}
	// 没有装箱元素时保持别名；快照一律拷贝。
	plain := map[int64]any{1: int64(2)}
	out := UnboxCarrier(plain).(map[int64]any)
	out[3] = int64(4)
	if len(plain) != 2 {
		t.Fatal("Unbox without boxed elements must keep aliasing")
	}
	snap := UnboxSnapshot(NewValue("map<int64,any>", plain)).(map[int64]any)
	snap[5] = int64(6)
	if len(plain) != 2 {
		t.Fatal("UnboxSnapshot must copy")
	}
	// 不含 any 槽位的容器不拷贝。
	strs := []string{"a"}
	if s := UnboxSnapshot(NewValue("array<string>", strs)).([]string); &s[0] != &strs[0] {
		t.Fatal("slices without any slots must not be copied")
	}
}
