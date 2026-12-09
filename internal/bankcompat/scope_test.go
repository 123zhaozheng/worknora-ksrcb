package bankcompat

import (
	"errors"
	"strings"
	"testing"
)

func TestExplicitSearchSelection(t *testing.T) {
	for _, in := range []input{
		{Query: "正常查询"},
		{KBIDs: []string{"a", "a"}, Query: "正常查询"},
		{KBIDs: []string{"a", "b", "c"}, Query: "正常查询"},
		{KBIDs: []string{"a b"}, Query: "正常查询"},
		{KBIDs: []string{"a"}, Query: "   "},
		{KBIDs: []string{"a"}, Query: "换行\n"},
		{KBIDs: []string{"a"}, Query: strings.Repeat("文", maxTermRunes+1)},
	} {
		if _, err := validate(in); !errors.Is(err, errInvalid) {
			t.Fatalf("expected invalid selection, got %v", err)
		}
	}
	s, err := validate(input{KBIDs: []string{"memo-2", "memo-1"}, Query: " 个人信息管理 "})
	if err != nil || s.term != "个人信息管理" || s.ids != [2]string{"memo-1", "memo-2"} || s.count != 2 {
		t.Fatalf("unexpected selection %+v: %v", s, err)
	}
}

func TestEveryExplicitScopeMustBeVerifiedNativeAndOrdinary(t *testing.T) {
	s, err := validate(input{KBIDs: []string{"memo-1", "memo-2"}, Query: "双人复核"})
	if err != nil {
		t.Fatal(err)
	}
	first := candidate{tenant: 9, id: "memo-1", nativeGrant: true, ordinary: true}
	second := candidate{tenant: 9, id: "memo-2", nativeGrant: true, ordinary: true}
	for _, rows := range [][]candidate{
		{}, {first}, {first, first}, {first, second, second},
		{first, {tenant: 8, id: second.id, nativeGrant: true, ordinary: true}},
		{first, {tenant: 9, id: second.id, nativeGrant: true, ordinary: false}},
		{first, {tenant: 9, id: second.id, nativeGrant: false, ordinary: true}},
		{first, {tenant: 9, id: "unselected", nativeGrant: true, ordinary: true}},
	} {
		if got, err := bind(9, s, rows); got != (scope{}) || !errors.Is(err, errDenied) {
			t.Fatalf("incomplete/denied set produced any scope: %+v %v", got, err)
		}
	}
	got, err := bind(9, s, []candidate{second, first})
	if err != nil || !got.contains(9, first.id) || !got.contains(9, second.id) ||
		got.contains(8, first.id) || got.contains(9, "unselected") {
		t.Fatalf("unexpected bound scope %+v %v", got, err)
	}
}
