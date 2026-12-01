package runtime

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/ast"
	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/compiler"
	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// 本文件按语义级别分组：级别的选取、能力表与 runtime 的一致性、v1 冻结的运行期结果。
// 其余 runtime 测试的程序不声明 lang，都是 wflang/v1 的测试。

func runAtLevel(t *testing.T, lang, body string) (types.Value, *Executor, error) {
	t.Helper()
	src := `{"lang":"` + lang + `","program":` + body + `}`
	if lang == "" {
		src = body
	}
	prog, err := compiler.ParseProgram([]byte(src))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	exec := NewExecutor(context.Background(), NewScope(), nil, nil, Budget{})
	v, err := exec.RunProgram(prog)
	return v, exec, err
}

func TestLevelComesFromProgramLang(t *testing.T) {
	cases := []struct {
		lang string
		want capability.Level
	}{
		{"", capability.V1},
		{"wflang/v1", capability.V1},
		{"wflang/v2", capability.V2},
		// 引入级别之前任何 lang 都按 v1 执行，冻结。
		{"wflang/v3", capability.V1},
	}
	exec := NewExecutor(context.Background(), NewScope(), nil, nil, Budget{})
	if exec.Level() != capability.V1 {
		t.Fatalf("level before RunProgram = %s, want v1", exec.Level())
	}
	for _, tc := range cases {
		_, exec, err := runAtLevel(t, tc.lang, `[{"return":{"literal":{"type":"int64","value":"1"}}}]`)
		if err != nil {
			t.Fatalf("lang %q: %v", tc.lang, err)
		}
		if exec.Level() != tc.want {
			t.Fatalf("lang %q: level %s, want %s", tc.lang, exec.Level(), tc.want)
		}
	}
}

// runtime 的每个内建运算在能力表里有一行 builtin.<名字>，反之亦然。
func TestBuiltinsMatchCapabilityTable(t *testing.T) {
	var runtimeNames, tableNames []string
	for name := range builtinOps {
		runtimeNames = append(runtimeNames, name)
	}
	for _, f := range capability.Features() {
		if f.Layer == capability.LayerBuiltin {
			tableNames = append(tableNames, strings.TrimPrefix(f.ID, "builtin."))
		}
	}
	sort.Strings(runtimeNames)
	sort.Strings(tableNames)
	if strings.Join(runtimeNames, " ") != strings.Join(tableNames, " ") {
		t.Fatalf("builtins differ\nruntime: %v\ntable:   %v", runtimeNames, tableNames)
	}
}

// types 包的每个内置语言类型在能力表里有一行 type.<名字>。
func TestTypesMatchCapabilityTable(t *testing.T) {
	for _, name := range []string{
		types.TUint8, types.TUint16, types.TUint32, types.TUint64,
		types.TInt8, types.TInt16, types.TInt32, types.TInt64,
		types.TFloat32, types.TFloat64, types.TBoolean, types.TString,
		types.TNull, types.TError, types.TBigInt, types.TBigDecimal, types.TAny,
	} {
		f, ok := capability.Lookup("type." + name)
		if !ok || f.Layer != capability.LayerType || f.V1 != capability.Supported {
			t.Errorf("type.%s missing from the capability table", name)
		}
	}
}

// v1 冻结：值语义敏感处的运行期结果。每个用例在每个级别执行；能力表里对应特性在该级别的
// 实际状态是 Supported 时结果应是 goResult，否则是 v1 的结果。
func TestV1FrozenRuntimeResults(t *testing.T) {
	cases := []struct {
		name     string
		feature  string
		body     string
		v1       string
		goResult string
	}{
		{
			// 两个 ptr.new 的指针按内容比较（Go 按地址：false）。
			name:    "scalar pointers compare by content",
			feature: "semantics.pointer-cell",
			body: `[{"let":{"p":{"ptr.new":[{"literal":{"type":"string","value":"int64"}}]}}},
				{"let":{"q":{"ptr.new":[{"literal":{"type":"string","value":"int64"}}]}}},
				{"return":{"==":[{"var":"p"},{"var":"q"}]}}]`,
			v1: "true", goResult: "false",
		},
	}
	for _, level := range capability.Levels() {
		t.Run(string(level), func(t *testing.T) {
			for _, tc := range cases {
				v, _, err := runAtLevel(t, string(level), tc.body)
				if err != nil {
					t.Fatalf("%s: %v", tc.name, err)
				}
				want := tc.v1
				if capability.Effective(level, tc.feature) == capability.Supported {
					want = tc.goResult
				}
				if got := formatValue(v); got != want {
					t.Errorf("%s: got %s, want %s", tc.name, got, want)
				}
			}
		})
	}
}

func formatValue(v types.Value) string {
	switch x := v.Go().(type) {
	case bool:
		if x {
			return "true"
		}
		return "false"
	}
	return v.TypeName()
}

func TestTypeAssertionFailureIsErrTypeAssertion(t *testing.T) {
	_, _, err := runAtLevel(t, "", `[{"return":{"type.assert":[
		{"literal":{"type":"string","value":"a"}},{"literal":{"type":"string","value":"int64"}}]}}]`)
	var le *werr.LangError
	if !errors.As(err, &le) || le.Code != werr.CodeType {
		t.Fatalf("err = %v, want E_TYPE", err)
	}
	if !errors.Is(err, werr.ErrTypeAssertion) || errors.Is(err, werr.ErrPayloadDecode) {
		t.Fatalf("err = %v: want ErrTypeAssertion only", err)
	}
	// 其他 E_TYPE 不带子类。
	_, _, err = runAtLevel(t, "", `[{"return":{"+":[
		{"literal":{"type":"string","value":"a"}},{"literal":{"type":"int64","value":"1"}}]}}]`)
	if !errors.As(err, &le) || le.Code != werr.CodeType {
		t.Fatalf("err = %v, want E_TYPE", err)
	}
	if errors.Is(err, werr.ErrTypeAssertion) || errors.Is(err, werr.ErrPayloadDecode) {
		t.Fatalf("err = %v carries a subclass", err)
	}
}

// 不经 RunProgram 的入口用 SetLevel 指定级别；RunProgram 仍以程序的 lang 为准。
func TestSetLevelForDirectEntryPoints(t *testing.T) {
	exec := NewExecutor(context.Background(), NewScope(), nil, nil, Budget{})
	exec.SetLevel(capability.V2)
	prog, err := compiler.ParseProgram([]byte(`[{"return":{"literal":{"type":"int64","value":"1"}}}]`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := exec.Eval(prog.Body[0].(*ast.Return).Expr); err != nil {
		t.Fatal(err)
	}
	if exec.Level() != capability.V2 {
		t.Fatalf("level after Eval = %s, want v2", exec.Level())
	}
	if _, err := exec.RunProgram(prog); err != nil {
		t.Fatal(err)
	}
	if exec.Level() != capability.V1 {
		t.Fatalf("RunProgram of a v1 program left level %s", exec.Level())
	}
}

// valueMatchesType 在类型名不同时按 carrier 的反射类型回退：标为 any 的 int64 carrier 能通过
// type.is / type.assert 的 int64 判断，断言结果重新标成 int64。v1 冻结这条回退路径。
func TestV1FrozenAssertReflectFallback(t *testing.T) {
	for _, level := range capability.Levels() {
		t.Run(string(level), func(t *testing.T) {
			scope := NewScope()
			scope.LetReadOnly("x", types.NewValue(types.TAny, int64(3)))
			body := `[{"let":{"is":{"type.is":[{"var":"x"},{"literal":{"type":"string","value":"int64"}}]}}},
				{"let":{"v":{"type.assert":[{"var":"x"},{"literal":{"type":"string","value":"int64"}}]}}},
				{"let":{"s":{"type.is":[{"var":"x"},{"literal":{"type":"string","value":"string"}}]}}},
				{"return":{"tuple":[{"var":"is"},{"var":"v"},{"var":"s"}]}}]`
			prog, err := compiler.ParseProgram([]byte(`{"lang":"` + string(level) + `","program":` + body + `}`))
			if err != nil {
				t.Fatal(err)
			}
			v, err := NewExecutor(context.Background(), scope, nil, nil, Budget{}).RunProgram(prog)
			if err != nil {
				t.Fatal(err)
			}
			items, ok := types.UnpackTuple(v)
			if !ok || len(items) != 3 {
				t.Fatalf("result %v", v)
			}
			if items[0].Go() != true || items[1].TypeName() != types.TInt64 || items[1].Go() != int64(3) || items[2].Go() != false {
				t.Fatalf("got is=%v assert=%s:%v isString=%v", items[0].Go(), items[1].TypeName(), items[1].Go(), items[2].Go())
			}
		})
	}
}
