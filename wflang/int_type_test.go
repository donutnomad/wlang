package wflang_test

import (
	"context"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/wflang"
)

func runLang(t *testing.T, lang, body string) (wflang.Value, error) {
	t.Helper()
	src := `{"lang":"` + lang + `","program":` + body + `}`
	eng := wflang.NewEngine(wflang.EngineOptions{Registry: wflang.DefaultRegistry()})
	prog, err := eng.CompileJSON([]byte(src))
	if err != nil {
		return wflang.Value{}, err
	}
	return prog.Run(context.Background(), wflang.RunOptions{})
}

// int、uint 字面量只在 v2 存在；v1 的错误不变。
func TestIntLiteralByLevel(t *testing.T) {
	body := `[{"return":{"+":[{"literal":{"type":"int","value":"2"}},{"literal":{"type":"int","value":"3"}}]}}]`
	if _, err := runLang(t, "wflang/v1", body); err == nil || !strings.Contains(err.Error(), "platform-dependent type") {
		t.Fatalf("v1 err = %v", err)
	}
	v, err := runLang(t, "wflang/v2", body)
	if err != nil || v.TypeName() != "int" || v.Go() != 5 {
		t.Fatalf("v2 = %s %#v %v", v.TypeName(), v.Go(), err)
	}
}

// int 与 int64 是不同类型：混合运算报类型错误，比较结果为 false。
func TestIntAndInt64AreDistinct(t *testing.T) {
	mixed := `[{"return":{"+":[{"literal":{"type":"int","value":"2"}},{"literal":{"type":"int64","value":"3"}}]}}]`
	if _, err := runLang(t, "wflang/v2", mixed); err == nil || !strings.Contains(err.Error(), "matching types") {
		t.Fatalf("err = %v", err)
	}
	eq := `[{"return":{"==":[{"literal":{"type":"int","value":"2"}},{"literal":{"type":"int64","value":"2"}}]}}]`
	v, err := runLang(t, "wflang/v2", eq)
	if err != nil || v.Go() != false {
		t.Fatalf("== = %#v %v", v.Go(), err)
	}
}

// len 在 v2 返回 int，在 v1 返回 int64。
func TestLenResultTypeByLevel(t *testing.T) {
	body := `[{"return":{"arr.len":[{"literal":{"type":"array<string>","value":["a","b"]}}]}}]`
	v1, err := runLang(t, "wflang/v1", body)
	if err != nil || v1.TypeName() != "int64" {
		t.Fatalf("v1 = %s %v", v1.TypeName(), err)
	}
	v2, err := runLang(t, "wflang/v2", body)
	if err != nil || v2.TypeName() != "int" || v2.Go() != 2 {
		t.Fatalf("v2 = %s %#v %v", v2.TypeName(), v2.Go(), err)
	}
}
