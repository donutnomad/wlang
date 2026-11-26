package runtime

import (
	"testing"

	"github.com/donutnomad/wlang/registry"
	"github.com/donutnomad/wlang/types"
)

// A descriptor naming map<string,V> makes the registry build that map with an
// interface{} value carrier. A missing key still reads as V's zero value, so
// Go's `m[k] += v` / `m[k]++` / `v, ok := m[k]` work on a fresh local map.
func TestMapMissingKeyReadsValueTypeZeroWithDescriptor(t *testing.T) {
	for _, tc := range []struct {
		valType string
		delta   string
		want    any
	}{
		{types.TInt64, "5", int64(5)},
		{types.TFloat64, "1.5", float64(1.5)},
		{types.TString, "a", "a"},
	} {
		t.Run(tc.valType, func(t *testing.T) {
			reg := registry.New()
			descriptor := types.TypeDescriptor{ID: "map[string]" + tc.valType, LanguageName: types.MapType(types.TString, tc.valType),
				Kind: types.TypeKindMap, Key: types.TString, Elem: tc.valType}
			descriptor.Fingerprint = types.DescriptorFingerprint(descriptor)
			if err := reg.BindDescriptors(map[string]types.TypeDescriptor{descriptor.ID: descriptor}); err != nil {
				t.Fatalf("BindDescriptors: %v", err)
			}
			key := `{"literal":{"type":"string","value":"k"}}`
			delta := `{"literal":{"type":"` + tc.valType + `","value":"` + tc.delta + `"}}`
			src := `[
				{"let":{"m":{"map":{"type":["string","` + tc.valType + `"],"value":{}}}}},
				{"let":{"pair":{"map.get":[{"var":"m"},` + key + `]}}},
				{"expr":{"map.set":[{"var":"m"},` + key + `,{"+":[{"map.value":[{"var":"m"},` + key + `]},` + delta + `]}]}},
				{"return":{"map.value":[{"var":"m"},` + key + `]}}
			]`
			got, err := runSrcWithRegistry(t, src, reg, nil)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
			if got.TypeName() != tc.valType || got.Go() != tc.want {
				t.Fatalf("want %s=%v, got %s=%v", tc.valType, tc.want, got.TypeName(), got.Go())
			}
		})
	}
}
