package ranking

import (
	"reflect"
	"testing"
)

func TestDecodeTokens(t *testing.T) {
	for _, raw := range []string{`[0,1,2]`, `["0","1","2"]`, `[0,"1",2]`} {
		got, err := DecodeTokens([]byte(raw))
		if err != nil || !reflect.DeepEqual(got, []int{0, 1, 2}) {
			t.Fatalf("DecodeTokens(%s) = %v, %v", raw, got, err)
		}
	}
	for _, raw := range []string{`[-1]`, `[1.0]`, `[1e0]`, `["-1"]`, `["1.0"]`, `["1e0"]`, `["+1"]`, `[" 1"]`, `["999999999999999999999999999999999"]`, `[true]`, `[null]`, `[{}]`} {
		if _, err := DecodeTokens([]byte(raw)); err == nil {
			t.Fatalf("DecodeTokens(%s) accepted invalid index", raw)
		}
	}
}
