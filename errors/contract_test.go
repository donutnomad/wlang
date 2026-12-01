package errors

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"strconv"
	"strings"
	"testing"
)

// 错误码清单冻结：字符串与分类都不能改。新增错误码在 Codes 末尾追加并在这里加一行。
func TestErrorCodeContract(t *testing.T) {
	want := []CodeInfo{
		{"E_JSON_DECODE", ClassStatic},
		{"E_AST_SHAPE", ClassStatic},
		{"E_OPERATOR_NOT_FOUND", ClassStatic},
		{"E_AMBIGUOUS_OVERLOAD", ClassStatic},
		{"E_INVALID_CONTROL_FLOW", ClassStatic},
		{"E_RUNTIME", ClassGoPanic},
		{"E_PANIC", ClassGoPanic},
		{"E_NIL_RECEIVER", ClassGoPanic},
		{"E_TYPE", ClassProgramDefect},
		{"E_READONLY_VAR", ClassProgramDefect},
		{"E_SYMBOL", ClassProgramDefect},
		{"E_BUDGET", ClassBudget},
		{"E_CAPABILITY", ClassHost},
		{"E_HOST", ClassHost},
		{"E_LANG_VERSION_CONFLICT", ClassSession},
		{"E_YIELD_TOKEN_MISMATCH", ClassSession},
		{"E_ROUTINE", ClassSession},
	}
	got := Codes()
	if len(got) != len(want) {
		t.Fatalf("Codes() has %d entries, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("Codes()[%d] = %v, want %v", i, got[i], want[i])
		}
		if ClassOf(want[i].Code) != want[i].Class {
			t.Errorf("ClassOf(%s) = %s", want[i].Code, ClassOf(want[i].Code))
		}
	}
	if ClassOf("E_UNKNOWN") != "" {
		t.Error("unknown code has a class")
	}
}

func TestSubclassSentinelsKeepCodeAndMessage(t *testing.T) {
	err := Newf(CodeType, "decode x: bad").WithPath("/a")
	err.Cause = ErrPayloadDecode
	if err.Error() != "[E_TYPE] decode x: bad (at /a)" {
		t.Fatalf("Error() = %q", err.Error())
	}
	if !errors.Is(err, ErrPayloadDecode) || errors.Is(err, ErrTypeAssertion) {
		t.Fatal("subclass sentinel not matched")
	}
	if !errors.Is(err, New(CodeType, "")) {
		t.Fatal("code match lost")
	}
}

// 反向检查：errors.go 里每个 Code* 常量都在 Codes() 清单里。
func TestEveryCodeConstantIsInContract(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "errors.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	listed := map[string]bool{}
	for _, c := range Codes() {
		listed[c.Code] = true
	}
	found := 0
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if !strings.HasPrefix(name.Name, "Code") || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok {
					continue
				}
				code, _ := strconv.Unquote(lit.Value)
				found++
				if !listed[code] {
					t.Errorf("%s = %q is missing from Codes()", name.Name, code)
				}
			}
		}
	}
	if found != len(Codes()) {
		t.Fatalf("errors.go declares %d Code* constants, Codes() lists %d", found, len(Codes()))
	}
}
