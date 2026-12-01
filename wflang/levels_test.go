package wflang_test

import (
	"context"
	"testing"

	"github.com/donutnomad/wlang/capability"
	"github.com/donutnomad/wlang/runtime"
	"github.com/donutnomad/wlang/wflang"
)

// 语义级别随程序携带：封套的 lang 决定 Program.Level；不带封套的程序是 v1。
func TestProgramLevelFromEnvelope(t *testing.T) {
	eng := wflang.NewEngine(wflang.EngineOptions{Registry: wflang.DefaultRegistry()})
	cases := map[string]capability.Level{
		`[{"return":{"literal":{"type":"int64","value":"1"}}}]`:                                capability.V1,
		`{"lang":"wflang/v1","program":[{"return":{"literal":{"type":"int64","value":"1"}}}]}`: capability.V1,
		`{"lang":"wflang/v2","program":[{"return":{"literal":{"type":"int64","value":"1"}}}]}`: capability.V2,
		`{"lang":"wflang/v9","program":[{"return":{"literal":{"type":"int64","value":"1"}}}]}`: capability.V1,
	}
	for src, want := range cases {
		prog, err := eng.CompileJSON([]byte(src))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if prog.Level() != want {
			t.Fatalf("%s: level %s, want %s", src, prog.Level(), want)
		}
		if _, err := prog.Run(context.Background(), wflang.RunOptions{}); err != nil {
			t.Fatalf("%s: run: %v", src, err)
		}
	}
}

// v2 会话里不带封套、以及封套没写 lang 的片段按 v2 执行；带 v1 封套的片段与会话冲突。
func TestSessionFragmentsUseSessionLevel(t *testing.T) {
	var levels []capability.Level
	defer wflang.SetExecutorHookForTest(func(e *runtime.Executor) { levels = append(levels, e.Level()) })()
	eng := wflang.NewEngine(wflang.EngineOptions{Registry: wflang.DefaultRegistry()})
	sess, err := eng.NewSession(wflang.SessionOptions{Lang: string(capability.V2)})
	if err != nil {
		t.Fatal(err)
	}
	for _, frag := range []string{
		`{"let":{"x":{"literal":{"type":"int64","value":"1"}}}}`,
		`{"program":[{"let":{"y":{"literal":{"type":"int64","value":"2"}}}}]}`,
		`{"lang":"wflang/v2","program":[{"let":{"z":{"literal":{"type":"int64","value":"3"}}}}]}`,
	} {
		if _, err := sess.AppendRun(context.Background(), []byte(frag)); err != nil {
			t.Fatalf("%s: %v", frag, err)
		}
	}
	if len(levels) != 3 {
		t.Fatalf("executed %d fragments, want 3", len(levels))
	}
	for i, l := range levels {
		if l != capability.V2 {
			t.Fatalf("fragment %d ran at %s, want v2", i, l)
		}
	}
	if _, err := sess.AppendRun(context.Background(), []byte(`{"lang":"wflang/v1","program":[{"return":{"var":"x"}}]}`)); err == nil {
		t.Fatal("v1 envelope accepted by a v2 session")
	}

	// v1 会话不受影响：封套没写 lang 时仍是 v1。
	levels = nil
	v1, err := eng.NewSession(wflang.SessionOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := v1.AppendRun(context.Background(), []byte(`{"program":[{"let":{"x":{"literal":{"type":"int64","value":"1"}}}}]}`)); err != nil {
		t.Fatal(err)
	}
	if len(levels) != 1 || levels[0] != capability.V1 {
		t.Fatalf("v1 session levels %v", levels)
	}
}

// EvalAt 不经 RunProgram，按程序的 lang 设置级别。
func TestEvalAtUsesProgramLevel(t *testing.T) {
	var got capability.Level
	defer wflang.SetExecutorHookForTest(func(e *runtime.Executor) { got = e.Level() })()
	eng := wflang.NewEngine(wflang.EngineOptions{Registry: wflang.DefaultRegistry()})
	prog, err := eng.CompileJSON([]byte(`{"lang":"wflang/v2","program":[{"return":{"literal":{"type":"int64","value":"1"}}}]}`))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := prog.EvalAt(context.Background(), "/program/0/return/literal", wflang.RunOptions{}); err != nil {
		t.Fatal(err)
	}
	if got != capability.V2 {
		t.Fatalf("EvalAt level %s, want v2", got)
	}
}
