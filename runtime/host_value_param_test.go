package runtime

import (
	"testing"

	"github.com/donutnomad/wlang/registry"
	"github.com/donutnomad/wlang/types"
)

type valueParamHost struct{}

// Kind reports the language type name and whether the carrier is nil.
func (valueParamHost) Kind(v types.Value, raw any) string {
	nilCarrier := "set"
	if v.Go() == nil {
		nilCarrier = "nil"
	}
	if raw != nil {
		nilCarrier += "+raw"
	}
	return v.TypeName() + ":" + nilCarrier
}

// A host parameter declared as types.Value receives the language value with
// its type name; other parameters keep receiving the Go carrier.
func TestHostParamTypesValueReceivesLanguageValue(t *testing.T) {
	reg := registry.New()
	if err := reg.BindGoPackageAuto("host", valueParamHost{}); err != nil {
		t.Fatalf("BindGoPackageAuto: %v", err)
	}
	for _, tc := range []struct{ arg, want string }{
		{`{"array":{"elem":"string","items":[]}}`, "array<string>:set+raw"},
		{`{"zero":"array<int64>"}`, "array<int64>:set+raw"},
		{`{"literal":{"type":"int64","value":"3"}}`, "int64:set+raw"},
		{`{"literal":{"type":"null","value":null}}`, "null:nil"},
	} {
		src := `[{"let":{"x":` + tc.arg + `}},{"return":{"Kind":[{"pkg":"host"},{"var":"x"},{"var":"x"}]}}]`
		got, err := runSrcWithRegistry(t, src, reg, nil)
		if err != nil {
			t.Fatalf("%s: %v", tc.arg, err)
		}
		if got.Go() != tc.want {
			t.Fatalf("%s: Kind = %v, want %s", tc.arg, got.Go(), tc.want)
		}
	}
}
