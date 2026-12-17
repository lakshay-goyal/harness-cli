package build_test

import (
	"reflect"
	"testing"

	"harness_cli/compile-target/definitions"
	"harness_cli/internal/models/designmodels"
)

// 012 slice 8 review F02: the rules that lint and the targets share have one home in definitions.

func TestOnFailRouteTextReadsARouteAfterTrimming(t *testing.T) {
	cases := []struct {
		onFail         string
		expectedTarget string
		expectedRoute  bool
	}{
		{"route(next)", "next", true},
		{" route(nobody) ", "nobody", true},
		{"route()", "", true},
		{"route( a )", " a ", true},
		{"stop", "", false},
		{"tell the owner", "", false},
		{"", "", false},
	}
	for _, testCase := range cases {
		target, isRoute := definitions.OnFailRouteText(testCase.onFail)
		if target != testCase.expectedTarget || isRoute != testCase.expectedRoute {
			t.Errorf("%q: got (%q, %v), want (%q, %v)", testCase.onFail, target, isRoute, testCase.expectedTarget, testCase.expectedRoute)
		}
	}
}

func TestHasKnownOnFailFormAgreesForEveryText(t *testing.T) {
	cases := map[string]bool{
		"": true, "stop": true, " stop ": true, "route(a)": true, " route(nobody)": true,
		"route()": false, "route( )": false, "Stop": false, "tell the owner": false,
	}
	for onFail, expected := range cases {
		if got := definitions.HasKnownOnFailForm(onFail); got != expected {
			t.Errorf("%q: got %v, want %v", onFail, got, expected)
		}
	}
}

func TestRepeatedNodeIndexesListsEveryLaterCopy(t *testing.T) {
	nodes := []designmodels.SpecNode{{ID: "a"}, {ID: "b"}, {ID: "a"}, {ID: "a"}, {ID: "b"}}
	got := definitions.RepeatedNodeIndexes(nodes)
	if !reflect.DeepEqual(got, map[int]bool{2: true, 3: true, 4: true}) {
		t.Errorf("got %v", got)
	}
}
