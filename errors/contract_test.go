package errors

import (
	"errors"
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
