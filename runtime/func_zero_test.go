package runtime

import (
	"strings"
	"testing"

	"github.com/donutnomad/wlang/registry"
	"github.com/donutnomad/wlang/types"
)

// `var fib func(int64) int64` is a nil function; assigning a closure that
// calls fib makes a recursive closure, like Go.
func TestFuncTypeZeroIsNilFunctionAndRecursiveClosure(t *testing.T) {
	src := `[
		{"let":{"fib":{"zero":"func<(int64)->int64>"}}},
		{"set":{"fib":{"fn":{"params":[["n","int64"]],"returns":["int64"],"do":[
			{"if":{"cond":{"<":[{"var":"n"},{"literal":{"type":"int64","value":"2"}}]},
				"then":[{"return":{"var":"n"}}]}},
			{"return":{"+":[
				{"call":{"fn":{"var":"fib"},"args":[{"-":[{"var":"n"},{"literal":{"type":"int64","value":"1"}}]}]}},
				{"call":{"fn":{"var":"fib"},"args":[{"-":[{"var":"n"},{"literal":{"type":"int64","value":"2"}}]}]}}
			]}}
		]}}}},
		{"return":{"call":{"fn":{"var":"fib"},"args":[{"literal":{"type":"int64","value":"10"}}]}}}
	]`
	for name, reg := range map[string]*registry.Registry{"no registry": nil, "registry": registry.New()} {
		var got types.Value
		var err error
		if reg == nil {
			got, err = runSrc(t, src)
		} else {
			got, err = runSrcWithRegistry(t, src, reg, nil)
		}
		if err != nil {
			t.Fatalf("%s: run: %v", name, err)
		}
		if got.Go() != int64(55) {
			t.Fatalf("%s: fib(10) = %v", name, got.Go())
		}
	}

	_, err := runSrc(t, `[
		{"let":{"f":{"zero":"func<(int64)->int64>"}}},
		{"return":{"call":{"fn":{"var":"f"},"args":[{"literal":{"type":"int64","value":"1"}}]}}}
	]`)
	if err == nil || !strings.Contains(err.Error(), "E_RUNTIME") || !strings.Contains(err.Error(), "nil function") {
		t.Fatalf("calling a nil function: want E_RUNTIME, got %v", err)
	}
}
