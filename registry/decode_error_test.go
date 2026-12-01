package registry

import (
	"encoding/json"
	"errors"
	"testing"

	werr "github.com/donutnomad/wlang/errors"
	"github.com/donutnomad/wlang/types"
)

// 载荷解码失败是 E_TYPE 且 errors.Is(err, ErrPayloadDecode)；其他 codec 错误（校验、导入）不带这个子类。
func TestPayloadDecodeErrorsCarrySubclass(t *testing.T) {
	r := New()
	bindCodecDescriptors(t, r)
	for _, raw := range []string{``, `"x"`, `{"bad":`} {
		_, err := r.DecodeJSONValue("flows.Result", json.RawMessage(raw))
		var le *werr.LangError
		if !errors.As(err, &le) || le.Code != werr.CodeType {
			t.Fatalf("decode %q: err = %v, want E_TYPE", raw, err)
		}
		if !errors.Is(err, werr.ErrPayloadDecode) {
			t.Fatalf("decode %q: err = %v lacks ErrPayloadDecode", raw, err)
		}
	}
	err := r.ValidateValue("flows.Result", types.NewValue(types.TString, "x"), "/")
	if err == nil || errors.Is(err, werr.ErrPayloadDecode) {
		t.Fatalf("validate: err = %v, want a non-decode error", err)
	}
}
