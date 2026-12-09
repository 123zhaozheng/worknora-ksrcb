package access

import (
	"context"
	"errors"
	"testing"
)

type copyScopeIndex struct {
	controlled  string
	unavailable string
	calls       []string
}

func (i *copyScopeIndex) IsControlled(_ context.Context, tenant uint64, id string) (bool, error) {
	if tenant != 42 {
		return false, errors.New("unexpected native scope")
	}
	i.calls = append(i.calls, id)
	if id == i.unavailable {
		return false, errors.New("marker unavailable")
	}
	return id == i.controlled, nil
}

func TestBankCopyChecksBothNativeIDsAndFailsClosed(t *testing.T) {
	for _, tc := range []struct {
		name, src, dst, marked, outage string
		wantAllowed                    bool
		wantChecks                     int
	}{
		{"ordinary", "native-source", "native-target", "", "", true, 2},
		{"marked source", "native-source", "native-target", "native-source", "", false, 1},
		{"marked existing destination", "native-source", "native-target", "native-target", "", false, 2},
		{"lookup outage on reserved destination", "native-source", "reserved-native-target", "", "reserved-native-target", false, 2},
		{"unresolved native destination", "native-source", "", "", "", false, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			i := &copyScopeIndex{controlled: tc.marked, unavailable: tc.outage}
			err := RequireOrdinaryKBCopy(WithControlledLookup(context.Background(), i), 42, tc.src, tc.dst)
			if (err == nil) != tc.wantAllowed || len(i.calls) != tc.wantChecks {
				t.Fatalf("allowed=%v checks=%d", err == nil, len(i.calls))
			}
		})
	}
	if err := RequireOrdinaryKBCopy(WithControlledLookup(context.Background(), nil), 42, "source", "destination"); err == nil {
		t.Fatal("configured but absent authority appeared ordinary")
	}
}
