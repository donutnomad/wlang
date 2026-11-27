package runtime

import (
	"context"
	"strings"
	"testing"

	"github.com/donutnomad/wlang/compiler"
)

func TestArrayMakeLengthCapacityAndErrors(t *testing.T) {
	got, err := runSrc(t, `[
		{"let":{"xs":{"arr.make":[{"literal":{"type":"string","value":"int64"}},{"literal":{"type":"int64","value":"2"}},{"literal":{"type":"int64","value":"5"}}]}}},
		{"let":{"ys":{"arr.slice":[{"var":"xs"},{"literal":{"type":"int64","value":"0"}},{"literal":{"type":"int64","value":"4"}}]}}},
		{"return":{"+":[{"arr.cap":[{"var":"xs"}]},{"arr.len":[{"var":"ys"}]}]}}
	]`)
	if err != nil || got.Go() != int64(9) {
		t.Fatalf("cap(xs)+len(xs[:4]) = %v, %v; want 9", got.Go(), err)
	}
	got, err = runSrc(t, `[
		{"let":{"xs":{"arr.make":[{"literal":{"type":"string","value":"int64"}},{"literal":{"type":"int32","value":"2"}},{"literal":{"type":"uint8","value":"3"}}]}}},
		{"return":{"arr.cap":[{"var":"xs"}]}}
	]`)
	if err != nil || got.Go() != int64(3) {
		t.Fatalf("make with int32/uint8 sizes: cap = %v, %v; want 3", got.Go(), err)
	}
	for _, tc := range []struct{ args, want string }{
		{`{"literal":{"type":"int64","value":"-1"}}`, "makeslice: len out of range"},
		{`{"literal":{"type":"int64","value":"3"}},{"literal":{"type":"int64","value":"2"}}`, "makeslice: cap out of range"},
		{`{"literal":{"type":"int64","value":"0"}},{"literal":{"type":"int64","value":"11"}}`, "MaxArrayLength exceeded"},
		{`{"literal":{"type":"int8","value":"-1"}}`, "makeslice: len out of range"},
		{`{"literal":{"type":"uint64","value":"18446744073709551615"}}`, "makeslice: len out of range"},
		{`{"literal":{"type":"uint8","value":"1"}},{"literal":{"type":"uint64","value":"9223372036854775808"}}`, "makeslice: cap out of range"},
		{`{"literal":{"type":"string","value":"1"}}`, "arr.make sizes must be integers"},
	} {
		prog, err := compiler.ParseProgram([]byte(`[{"return":{"arr.make":[{"literal":{"type":"string","value":"int64"}},` + tc.args + `]}}]`))
		if err != nil {
			t.Fatal(err)
		}
		_, err = NewExecutor(context.Background(), NewScope(), nil, nil, Budget{MaxArrayLength: 10}).RunProgram(prog)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("arr.make(%s): err = %v, want %q", tc.args, err, tc.want)
		}
	}
}
