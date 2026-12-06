package capability

import (
	"regexp"
	"testing"
)

func TestParseLevel(t *testing.T) {
	for lang, want := range map[string]Level{"": V1, "wflang/v1": V1, "wflang/v2": V2} {
		got, err := ParseLevel(lang)
		if err != nil || got != want {
			t.Fatalf("ParseLevel(%q) = %q, %v", lang, got, err)
		}
	}
	for _, lang := range []string{"wflang/v3", "v2", "wflang/v1.1"} {
		if _, err := ParseLevel(lang); err == nil {
			t.Fatalf("ParseLevel(%q) accepted", lang)
		}
	}
}

func TestLevelOfKeepsV1ForUnknownLang(t *testing.T) {
	for lang, want := range map[string]Level{"": V1, "wflang/v1": V1, "wflang/v2": V2, "wflang/v3": V1, "x": V1} {
		if got := LevelOf(lang); got != want {
			t.Fatalf("LevelOf(%q) = %q, want %q", lang, got, want)
		}
	}
}

var idPattern = regexp.MustCompile(`^(syntax|type|builtin|semantics)\.[^\s]+$`)

func TestTableShape(t *testing.T) {
	prefix := map[Layer]string{LayerSyntax: "syntax.", LayerType: "type.", LayerBuiltin: "builtin.", LayerSemantics: "semantics."}
	valid := map[Status]bool{Supported: true, Rejected: true, Differs: true, Planned: true}
	for _, f := range Features() {
		if !idPattern.MatchString(f.ID) {
			t.Errorf("%s: malformed ID", f.ID)
		}
		if p, ok := prefix[f.Layer]; !ok || f.ID[:len(p)] != p {
			t.Errorf("%s: layer %q does not match the ID prefix", f.ID, f.Layer)
		}
		if !valid[f.V1] || !valid[f.V2] {
			t.Errorf("%s: invalid status %q / %q", f.ID, f.V1, f.V2)
		}
		if f.V1 == Planned {
			t.Errorf("%s: v1 is frozen and cannot be planned", f.ID)
		}
		if f.Summary == "" {
			t.Errorf("%s: empty summary", f.ID)
		}
		if got, ok := Lookup(f.ID); !ok || got != f {
			t.Errorf("%s: Lookup mismatch", f.ID)
		}
	}
}

func TestPlannedFallsBackToV1(t *testing.T) {
	f, ok := Lookup("semantics.named-type-identity")
	if !ok || f.At(V2) != Planned {
		t.Fatalf("named-type-identity: %+v", f)
	}
	if f.Effective(V2) != Differs || Effective(V2, f.ID) != Differs {
		t.Fatal("planned v2 feature must behave as v1")
	}
	if Effective(V1, "no.such.feature") != "" {
		t.Fatal("unknown feature has a status")
	}
}
