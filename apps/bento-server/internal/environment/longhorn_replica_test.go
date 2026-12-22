package environment

import (
	"strings"
	"testing"
)

func TestIndependentReplicas(t *testing.T) {
	const peers = `{"items":[
		{"metadata":{"uid":"a"},"spec":{"volumeName":"v","nodeID":"s1","healthyAt":"2026-12-22T01:00:00Z"},"status":{"currentState":"running"}},
		{"metadata":{"uid":"b"},"spec":{"volumeName":"v","nodeID":"s3","healthyAt":"2026-12-22T01:00:00Z"},"status":{"currentState":"running"}},
		{"metadata":{"uid":"c"},"spec":{"volumeName":"v","nodeID":"s4","healthyAt":"2026-12-22T01:00:00Z"},"status":{"currentState":"running"}}
	]}`
	if independentReplicas([]byte(peers), "v", "s2") == nil {
		t.Fatal("independent peers rejected")
	}
	for _, s := range []string{"", "{}", strings.Replace(peers, "s3", "s1", 1), strings.Replace(peers, "s3", "s2", 1), strings.Replace(peers, "s3", "", 1), strings.Replace(peers, `"s3"`, `"s3","failedAt":"yesterday"`, 1), strings.Replace(peers, `"v"`, `"other"`, 1), strings.Replace(peers, "]", `,{"spec":{"volumeName":"v","nodeID":"s2"}}]`, 1)} {
		if independentReplicas([]byte(s), "v", "s2") != nil {
			t.Fatalf("accepted unsafe placement %s", s)
		}
	}
}
