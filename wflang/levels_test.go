package wflang_test

import (
	"context"
	"testing"

	"github.com/donutnomad/wlang/capability"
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

// v2 会话里不带封套的片段按 v2 执行，带 v1 封套的片段与会话冲突。
func TestSessionFragmentsUseSessionLevel(t *testing.T) {
	eng := wflang.NewEngine(wflang.EngineOptions{Registry: wflang.DefaultRegistry()})
	sess, err := eng.NewSession(wflang.SessionOptions{Lang: string(capability.V2)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := sess.AppendRun(context.Background(), []byte(`{"let":{"x":{"literal":{"type":"int64","value":"1"}}}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := sess.AppendRun(context.Background(), []byte(`{"lang":"wflang/v1","program":[{"return":{"var":"x"}}]}`)); err == nil {
		t.Fatal("v1 envelope accepted by a v2 session")
	}
}
