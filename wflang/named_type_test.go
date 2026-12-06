package wflang_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/types"
	"github.com/donutnomad/wlang/wflang"
)

// v2 具名类型身份（semantics.named-type-identity）的 runtime 行为，以及每条新路径在 v1 下的冻结结果。
// v1 的期望值是 P2d 之前的 main 上实测的结果。

const namedTypesJSON = `{
 "p.Status":{"id":"p.Status","language_name":"p.Status","kind":"alias","underlying":"string"},
 "p.Priority":{"id":"p.Priority","language_name":"p.Priority","kind":"alias","underlying":"int64"},
 "p.Names":{"id":"p.Names","language_name":"p.Names","kind":"alias","underlying":"[]string"},
 "p.Counts":{"id":"p.Counts","language_name":"p.Counts","kind":"alias","underlying":"map[string]int64"},
 "p.Box":{"id":"p.Box","language_name":"p.Box","kind":"record","fields":[
   {"go_name":"S","json_name":"S","type_id":"p.Status"},{"go_name":"N","json_name":"N","type_id":"p.Names"}]},
 "[]string":{"id":"[]string","language_name":"array<string>","kind":"slice","elem":"string"},
 "map[string]int64":{"id":"map[string]int64","language_name":"map<string,int64>","kind":"map","key":"string","elem":"int64"}
}`

func namedLit(typ, value string) string {
	return fmt.Sprintf(`{"literal":{"type":%q,"value":%q}}`, typ, value)
}

// runNamed 在 lang 级别运行 body（程序语句数组），返回「类型名 JSON」或「ERR 错误码」。
func runNamed(t *testing.T, lang, body string) string {
	t.Helper()
	reg := wflang.DefaultRegistry()
	src := `{"lang":"` + lang + `","types":` + namedTypesJSON + `,"program":` + body + `}`
	prog, err := wflang.NewEngine(wflang.EngineOptions{Registry: reg}).CompileJSON([]byte(src))
	if err != nil {
		return "COMPILE " + firstLine(err.Error())
	}
	v, err := prog.Run(context.Background(), wflang.RunOptions{})
	if err != nil {
		return "ERR " + firstLine(err.Error())
	}
	render := func(v types.Value) string {
		raw, err := reg.EncodeJSONValueAt(prog.Level(), v)
		if err != nil {
			return v.TypeName() + " encode-error"
		}
		return v.TypeName() + " " + string(raw)
	}
	if items, ok := types.UnpackTuple(v); ok {
		parts := make([]string, len(items))
		for i, item := range items {
			parts[i] = render(item)
		}
		return "(" + strings.Join(parts, "; ") + ")"
	}
	return render(v)
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return s
}

type namedCase struct {
	name string
	body string
	v1   string
	v2   string
}

var namedCases = []namedCase{
	{name: "retag",
		body: `[{"return":{"type.retag":[` + namedLit("string", "a") + `,` + namedLit("string", "p.Status") + `]}}]`,
		v1:   `ERR [E_OPERATOR_NOT_FOUND] no binding for operator "type.retag" on string (at /program/0/return/type.retag)`, v2: `p.Status "a"`},
	{name: "arith-named-zero",
		body: `[{"let":{"a":{"zero":"p.Priority"}}},{"return":{"+":[{"var":"a"},{"var":"a"}]}}]`,
		v1:   `ERR [E_TYPE] operator "+" not defined for p.Priority (at /program/1/return/+)`, v2: `p.Priority 0`},
	{name: "assert-ok-failure-zero",
		body: `[{"let":{"x":` + namedLit("string", "s") + `}},{"return":{"type.assert.ok":[{"var":"x"},` + namedLit("string", "p.Status") + `]}}]`,
		v1:   `(p.Status encode-error; boolean false)`, v2: `(p.Status ""; boolean false)`},
	{name: "assert-named-as-underlying",
		body: `[{"let":{"x":{"zero":"p.Status"}}},{"return":{"type.assert.ok":[{"var":"x"},` + namedLit("string", "string") + `]}}]`,
		v1:   `(string ""; boolean true)`, v2: `(string ""; boolean false)`},
	{name: "push-named-slice",
		body: `[{"let":{"t":{"zero":"p.Names"}}},{"arr.push":[{"var":"t"},` + namedLit("string", "a") + `]},{"return":{"var":"t"}}]`,
		v1:   `ERR [E_TYPE] arr.push target must be array, got p.Names (at /program/1/arr.push/0/var)`, v2: `p.Names ["a"]`},
	{name: "len-named-slice",
		body: `[{"let":{"t":{"zero":"p.Names"}}},{"return":{"arr.len":[{"var":"t"}]}}]`,
		v1:   `ERR [E_TYPE] arr.len target must be array, got p.Names (at /program/1/return/arr.len/0/var)`, v2: `int 0`},
	{name: "map-set-named-map",
		body: `[{"let":{"m":{"zero":"p.Counts"}}},{"return":{"map.len":[{"var":"m"}]}}]`,
		v1:   `ERR [E_TYPE] map op requires map<K,V> receiver, got p.Counts (at /program/1/return/map.len)`, v2: `int 0`},
	{name: "compare-named-order",
		body: `[{"let":{"a":{"zero":"p.Priority"}}},{"return":{"<":[{"var":"a"},{"var":"a"}]}}]`,
		v1:   `ERR [E_TYPE] cannot compare p.Priority`, v2: `boolean false`},
	{name: "concat-named-string",
		body: `[{"let":{"a":{"zero":"p.Status"}}},{"return":{"+":[{"var":"a"},{"var":"a"}]}}]`,
		v1:   `ERR [E_TYPE] operator "+" not defined for p.Status (at /program/1/return/+)`, v2: `p.Status ""`},
	{name: "struct-field-assign-unnamed-slice",
		body: `[{"let":{"b":{"zero":"p.Box"}}},{"set":{"b.N":{"array":{"elem":"string","items":[` + namedLit("string", "x") + `]}}}},{"return":{"var":"b.N"}}]`,
		v1:   `array<string> ["x"]`, v2: `p.Names ["x"]`},
	{name: "struct-field-assign-wrong-basic",
		body: `[{"let":{"b":{"zero":"p.Box"}}},{"set":{"b.S":` + namedLit("string", "x") + `}},{"return":{"var":"b.S"}}]`,
		v1:   `string "x"`, v2: `ERR [E_TYPE] expected p.Status, got string (at /program/1/set)`},
}

func TestNamedTypeRuntime(t *testing.T) {
	for _, tc := range namedCases {
		t.Run(tc.name, func(t *testing.T) {
			got1 := runNamed(t, string(capability.V1), tc.body)
			got2 := runNamed(t, string(capability.V2), tc.body)
			if got1 != tc.v1 {
				t.Errorf("v1: got %q, want %q", got1, tc.v1)
			}
			if got2 != tc.v2 {
				t.Errorf("v2: got %q, want %q", got2, tc.v2)
			}
		})
	}
}

// val.TypeOf：v2 对 Go int、uint 载体报 int、uint，v1 仍报 int64、uint64（P2c 遗留，v1 冻结）。
func TestValTypeOfByLevel(t *testing.T) {
	reg := wflang.DefaultRegistry()
	cases := []struct {
		name, arg, v1, v2 string
	}{
		{"int64", `{"literal":{"type":"int64","value":"1"}}`, "int64", "int64"},
		{"int", `{"literal":{"type":"int","value":"1"}}`, "", "int"},
		{"uint", `{"literal":{"type":"uint","value":"1"}}`, "", "uint"},
		{"string", `{"literal":{"type":"string","value":"a"}}`, "string", "string"},
	}
	for _, c := range cases {
		for _, level := range []string{"wflang/v1", "wflang/v2"} {
			want := c.v1
			if level == "wflang/v2" {
				want = c.v2
			}
			if want == "" {
				continue // v1 不接受 int、uint 字面量（P2c 冻结）
			}
			src := `{"lang":"` + level + `","program":[{"return":{"TypeOf":[{"pkg":"val"},` + c.arg + `]}}]}`
			prog, err := wflang.NewEngine(wflang.EngineOptions{Registry: reg}).CompileJSON([]byte(src))
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, level, err)
			}
			v, err := prog.Run(context.Background(), wflang.RunOptions{})
			if err != nil {
				t.Fatalf("%s %s: %v", c.name, level, err)
			}
			if got, _ := v.Go().(string); got != want {
				t.Errorf("%s %s: val.TypeOf = %q, want %q", c.name, level, got, want)
			}
		}
	}
}
