package deployment

import "testing"

func TestKnowledgeOnly(t *testing.T) {
	for _, tc := range []struct {
		v    string
		want bool
	}{{"", false}, {"full", false}, {"knowledge", true}, {"bad-value", true}} {
		t.Setenv("WEKNORA_DEPLOYMENT_PROFILE", tc.v)
		if got := KnowledgeOnly(); got != tc.want {
			t.Fatalf("%q returned %v", tc.v, got)
		}
	}
}
