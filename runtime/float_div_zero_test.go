package runtime

import (
	"math"
	"testing"
)

// Float division follows IEEE 754 like Go; only integer division by zero is a
// runtime error.
func TestFloatDivisionByZeroFollowsIEEE754(t *testing.T) {
	for _, tc := range []struct {
		typ, num string
		check    func(float64) bool
	}{
		{"float64", "2.5", func(f float64) bool { return math.IsInf(f, 1) }},
		{"float64", "-1", func(f float64) bool { return math.IsInf(f, -1) }},
		{"float64", "0", math.IsNaN},
		{"float32", "1", func(f float64) bool { return math.IsInf(f, 1) }},
		{"float32", "0", math.IsNaN},
	} {
		src := `[{"return":{"/":[{"literal":{"type":"` + tc.typ + `","value":"` + tc.num + `"}},{"literal":{"type":"` + tc.typ + `","value":"0"}}]}}]`
		v, err := runSrc(t, src)
		if err != nil {
			t.Fatalf("%s %s/0: %v", tc.typ, tc.num, err)
		}
		var got float64
		switch x := v.Go().(type) {
		case float64:
			got = x
		case float32:
			got = float64(x)
		}
		if v.TypeName() != tc.typ || !tc.check(got) {
			t.Fatalf("%s %s/0 = %s %v", tc.typ, tc.num, v.TypeName(), v.Go())
		}
	}
	if _, err := runSrc(t, `[{"return":{"/":[{"literal":{"type":"int64","value":"1"}},{"literal":{"type":"int64","value":"0"}}]}}]`); err == nil {
		t.Fatal("int64 1/0 should fail")
	}
}
