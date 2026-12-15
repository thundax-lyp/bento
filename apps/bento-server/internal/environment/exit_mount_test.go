package environment

import (
	"context"
	"encoding/json"
	"testing"
	"time"
)

func TestExitMountWait(t *testing.T) {
	now := time.Now()
	ctx := WithExitMountDeadline(context.Background(), now.Add(time.Second))
	for _, tc := range []struct {
		name, states string
		wait         bool
	}{
		{"creating", "[]", true},
		{"missing probe state", `[{"name":"dsh"}]`, true},
		{"only sidecar started", `[{"name":"sidecar","started":true},{"name":"dsh","started":false}]`, true},
		{"mount confirmed before readiness", `[{"name":"dsh","started":true,"ready":false}]`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var pod fields
			if err := json.Unmarshal([]byte(tc.states), &pod.Status.ContainerStatuses); err != nil {
				t.Fatal(err)
			}
			if pod.waitForExitMount(ctx, now) != tc.wait {
				t.Fatalf("want wait=%t", tc.wait)
			}
			if pod.waitForExitMount(context.Background(), now) {
				t.Fatal("ordinary stop delayed")
			}
			if pod.waitForExitMount(ctx, now.Add(time.Second)) {
				t.Fatal("wait continued at deadline")
			}
		})
	}
}
