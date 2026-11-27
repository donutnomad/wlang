package runtime

import (
	"strings"
	"testing"

	"github.com/donutnomad/wlang/types"
)

// Indexes, slice bounds and fori bounds accept every integer type, like Go;
// negative and too large values are runtime errors.
func TestIndexesAndLoopBoundsAcceptAnyIntegerType(t *testing.T) {
	xs := `{"let":{"xs":{"array":{"elem":"int64","items":[{"literal":{"type":"int64","value":"10"}},{"literal":{"type":"int64","value":"20"}},{"literal":{"type":"int64","value":"30"}}]}}}}`
	idx := func(typ, value string) string { return `{"literal":{"type":"` + typ + `","value":"` + value + `"}}` }
	for _, tc := range []struct {
		expr string
		want any
	}{
		{`{"arr.get":[{"var":"xs"},` + idx("int32", "1") + `]}`, int64(20)},
		{`{"arr.get":[{"var":"xs"},` + idx("uint8", "2") + `]}`, int64(30)},
		{`{"arr.len":[{"arr.slice":[{"var":"xs"},` + idx("uint16", "1") + `,` + idx("int8", "3") + `]}]}`, int64(2)},
	} {
		got, err := runSrc(t, `[`+xs+`,{"return":`+tc.expr+`}]`)
		if err != nil || got.Go() != tc.want {
			t.Fatalf("%s = %v, %v; want %v", tc.expr, got.Go(), err, tc.want)
		}
	}
	for _, expr := range []string{
		`{"arr.get":[{"var":"xs"},` + idx("int8", "-1") + `]}`,
		`{"arr.get":[{"var":"xs"},` + idx("uint64", "18446744073709551615") + `]}`,
		`{"arr.set":[{"var":"xs"},` + idx("uint8", "3") + `,` + idx("int64", "1") + `]}`,
		`{"arr.slice":[{"var":"xs"},` + idx("int16", "0") + `,` + idx("uint32", "4") + `]}`,
	} {
		_, err := runSrc(t, `[`+xs+`,{"return":`+expr+`}]`)
		if err == nil || !strings.Contains(err.Error(), "E_RUNTIME") || !strings.Contains(err.Error(), "out of range") {
			t.Fatalf("%s: err = %v, want E_RUNTIME out of range", expr, err)
		}
	}

	got, err := runSrc(t, `[
		{"let":{"last":{"literal":{"type":"int32","value":"0"}}}},
		{"fori":{"var":"i","from":{"literal":{"type":"int32","value":"0"}},"to":{"literal":{"type":"int32","value":"3"}},"do":[
			{"set":{"last":{"var":"i"}}}
		]}},
		{"return":{"var":"last"}}
	]`)
	if err != nil || got.TypeName() != types.TInt32 || got.Go() != int32(2) {
		t.Fatalf("fori over int32: last = %s %v, %v; want int32 2", got.TypeName(), got.Go(), err)
	}
}
