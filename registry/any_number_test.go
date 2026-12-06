package registry

import (
	"encoding/json"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
)

func anyBoxRegistry(t *testing.T) *Registry {
	t.Helper()
	r := New()
	err := r.BindDescriptors(map[string]types.TypeDescriptor{
		"p.Doc": {ID: "p.Doc", LanguageName: "p.Doc", Kind: types.TypeKindRecord, Fields: []types.FieldDescriptor{
			{GoName: "Meta", JSONName: "meta", TypeID: "any"},
			{GoName: "Count", JSONName: "count", TypeID: "int64"},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

const anyNumberPayload = `{"a":1,"b":[2,3.5,-4],"c":{"d":18446744073709551615,"e":1e2}}`

// any 槽位里的 JSON 数字：v1 整数解成 int64（放不下再 uint64），v2 与 encoding/json 一致是 float64。
func TestDecodeAnyNumbersByLevel(t *testing.T) {
	r := anyBoxRegistry(t)
	v1, err := r.DecodeJSONValueAt(capability.V1, "any", json.RawMessage(anyNumberPayload))
	if err != nil {
		t.Fatal(err)
	}
	m1 := v1.Go().(map[string]any)
	if m1["a"] != int64(1) || m1["b"].([]any)[0] != int64(2) || m1["b"].([]any)[1] != float64(3.5) ||
		m1["c"].(map[string]any)["d"] != uint64(18446744073709551615) || m1["c"].(map[string]any)["e"] != float64(100) {
		t.Fatalf("v1 decode = %#v", m1)
	}
	v2, err := r.DecodeJSONValueAt(capability.V2, "any", json.RawMessage(anyNumberPayload))
	if err != nil {
		t.Fatal(err)
	}
	m2 := v2.Go().(map[string]any)
	if m2["a"] != float64(1) || m2["b"].([]any)[0] != float64(2) || m2["b"].([]any)[2] != float64(-4) ||
		m2["c"].(map[string]any)["d"] != float64(18446744073709551615) || m2["c"].(map[string]any)["e"] != float64(100) {
		t.Fatalf("v2 decode = %#v", m2)
	}
	// 与 encoding/json 解码进 any 的结果逐项一致。
	var native any
	if err := json.Unmarshal([]byte(anyNumberPayload), &native); err != nil {
		t.Fatal(err)
	}
	if got, want := mustJSON(t, v2.Go()), mustJSON(t, native); got != want {
		t.Fatalf("v2 %s != encoding/json %s", got, want)
	}
}

// record 的 any 字段、array<any>、map<string,any> 同样按级别解码数字；声明了具体类型的字段不受影响。
func TestDecodeAnyNumbersInContainersByLevel(t *testing.T) {
	r := anyBoxRegistry(t)
	payload := json.RawMessage(`{"meta":{"n":7},"count":9007199254740993}`)
	for _, tc := range []struct {
		level capability.Level
		n     any
	}{{capability.V1, int64(7)}, {capability.V2, float64(7)}} {
		v, err := r.DecodeJSONValueAt(tc.level, "p.Doc", payload)
		if err != nil {
			t.Fatal(err)
		}
		rec, _ := types.AsRecord(v)
		meta, _ := rec.Field("Meta")
		if got := meta.Go().(map[string]any)["n"]; got != tc.n {
			t.Fatalf("%s meta.n = %#v, want %#v", tc.level, got, tc.n)
		}
		count, _ := rec.Field("Count")
		if count.Go() != int64(9007199254740993) {
			t.Fatalf("%s count = %#v", tc.level, count.Go())
		}
		arr, err := r.DecodeJSONValueAt(tc.level, "array<any>", json.RawMessage(`[1,"x"]`))
		if err != nil {
			t.Fatal(err)
		}
		if got := arr.Go().([]any)[0]; !sameNumber(got, tc.n, 1) {
			t.Fatalf("%s array<any>[0] = %#v", tc.level, got)
		}
	}
}

func sameNumber(got, want any, n int) bool {
	switch want.(type) {
	case int64:
		return got == int64(n)
	case float64:
		return got == float64(n)
	}
	return false
}

// 装箱值与裸值编码出相同的 JSON（两级相同）；v1 的槽位里没有装箱值，行为不变。
func TestEncodeBoxedAnySlotsMatchesBare(t *testing.T) {
	r := anyBoxRegistry(t)
	bare := types.NewValue("array<any>", []any{int64(1), "s", map[string]any{"k": []any{true}}})
	boxed := types.NewValue("array<any>", []any{
		types.NewValue(types.TInt64, int64(1)), types.NewValue(types.TString, "s"),
		types.NewValue("map<string,any>", map[string]any{"k": types.NewValue("array<any>", []any{types.NewValue(types.TBoolean, true)})}),
	})
	want, err := r.EncodeJSONValueAt(capability.V2, bare)
	if err != nil {
		t.Fatal(err)
	}
	got, err := r.EncodeJSONValueAt(capability.V2, boxed)
	if err != nil || string(got) != string(want) || string(got) != `[1,"s",{"k":[true]}]` {
		t.Fatalf("boxed = %s %v, bare = %s", got, err, want)
	}
	// 具名类型的装箱值按载体编码。
	named := types.NewValue("array<any>", []any{types.NewValue("p.Status", "ok")})
	if raw, err := r.EncodeJSONValueAt(capability.V2, named); err != nil || string(raw) != `["ok"]` {
		t.Fatalf("named boxed = %s %v", raw, err)
	}
	// 成环的装箱容器返回错误而不是无限递归。
	loop := map[string]any{}
	loop["self"] = types.NewValue("map<string,any>", loop)
	if _, err := r.EncodeJSONValueAt(capability.V2, types.NewValue("map<string,any>", loop)); err == nil {
		t.Fatal("cyclic boxed map encoded")
	}
}

func mustJSON(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}
