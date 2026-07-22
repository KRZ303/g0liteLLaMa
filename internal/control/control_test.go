package control

import (
	"reflect"
	"testing"
)

func TestContractsAreTransportFree(t *testing.T) {
	t.Parallel()

	for _, value := range []any{
		RuntimeControlConfig{},
		RuntimeStatus{},
		RunnerSpec{},
		RunnerPatch{},
		RunnerSnapshot{},
		RunnerSnapshotResponse{},
	} {
		typ := reflect.TypeOf(value)
		for index := 0; index < typ.NumField(); index++ {
			field := typ.Field(index)
			if field.Tag != "" {
				t.Fatalf("%s.%s has transport tag %q", typ.Name(), field.Name, field.Tag)
			}
		}
	}
}
