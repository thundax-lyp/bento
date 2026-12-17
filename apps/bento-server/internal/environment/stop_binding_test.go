package environment

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestKubernetesInspectStopBindingWithoutDSHReadiness(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	// The fixture accepts only reads of the original resources.
	kubectl := `#!/bin/sh
shift 7
if [ "$1" != get ]; then
    exit 1
fi
if [ "$2" = --raw ]; then
    case "$3" in
        */persistentvolumeclaims/*) set -- get pvc "${3##*/}" ;;
        */persistentvolumes/*) set -- get pv "${3##*/}" ;;
        */sandboxes/*) set -- get sandboxes.agents.x-k8s.io "${3##*/}" ;;
        */pods/*) set -- get pod "${3##*/}" ;;
        *) exit 1 ;;
    esac
fi
exec cat "$(dirname "$0")/$2-$3.json"
`
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(kubectl), 0700); err != nil {
		t.Fatal(err)
	}
	write := func(resource, name string, value object) {
		t.Helper()
		content, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, resource+"-"+name+".json"), content, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := Allocation{WorkspaceID: "workspace", MemberID: "member", Key: "initial", Template: "dsh"}
	claim, name, owner := names(a)
	k := Kubernetes{Kubeconfig: "fixture", Context: "fixture", Namespace: "sandbox", Template: a.Template, Image: "dsh:test"}
	write("pvc", claim, object{
		"metadata": object{"uid": "claim-uid", "labels": object{"bento-owner": owner}},
		"spec":     object{"volumeName": "pv-name"},
		"status":   object{"phase": "Bound"},
	})
	write("pv", "pv-name", object{
		"metadata": object{"uid": "volume-uid"},
		"spec":     object{"claimRef": object{"name": claim, "namespace": k.Namespace, "uid": "claim-uid"}},
		"status":   object{"phase": "Bound"},
	})
	write(sandboxResource, name, object{
		"metadata": object{"uid": "sandbox-uid", "labels": object{
			"bento-owner": owner, "bento-pvc": "claim-uid", "bento-pv": "volume-uid",
		}},
		"spec": object{"operatingMode": "Running"},
	})
	for _, tc := range []struct {
		name, controller, mountedClaim, node string
		want                                 bool
	}{
		{"scheduled but unready", "sandbox-uid", claim, "original-node", true},
		{"different sandbox", "other-sandbox", claim, "original-node", false},
		{"different claim", "sandbox-uid", "different-claim", "original-node", false},
		{"not scheduled", "sandbox-uid", claim, "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			write("pod", name, object{
				"metadata": object{
					"uid":             "pod-uid",
					"ownerReferences": []object{{"uid": tc.controller, "controller": true}},
				},
				"spec": object{
					"nodeName": tc.node,
					"volumes": []object{{"name": "workspace", "persistentVolumeClaim": object{
						"claimName": tc.mountedClaim,
					}}},
					"containers": []object{{"name": "dsh", "image": k.Image, "volumeMounts": []object{
						{"name": "workspace", "mountPath": "/workspace"},
					}}},
				},
				"status": object{"phase": "Pending"},
			})
			observation, err := k.InspectStopBinding(context.Background(), a)
			if !tc.want {
				if err == nil {
					t.Fatalf("accepted unverified stop binding: %+v", observation)
				}
				return
			}
			if err != nil || !observation.ConfirmsWriteBinding(a) || observation.Instance != "pod-uid" ||
				observation.Version != "sandbox-uid" || observation.Volume != "claim-uid/volume-uid" {
				t.Fatalf("incorrect original writer: %+v, %v", observation, err)
			}
			if observation.Confirms(a) || observation.Target != "" || observation.LaunchToken != "" {
				t.Fatalf("stop inspection published app access: %+v", observation)
			}
			target := StopTarget{Allocation: a, OperationID: "exit-close", Instance: observation.Instance,
				BindingVersion: observation.Version, Volume: observation.Volume}
			// No node fixture or patch support: waiting must yield without suspending.
			ctx := WithExitMountDeadline(context.Background(), time.Now().Add(time.Minute))
			if state, err := k.Stop(ctx, target); err != nil || state != StopPending {
				t.Fatalf("late Pod should wait without publishing a checkpoint: %v %v", state, err)
			}
			wrong := target
			wrong.Instance = "replacement"
			if state, err := k.Stop(ctx, wrong); err == nil || state != StopPending {
				t.Fatalf("wait hid a changed writer: %v %v", state, err)
			}
			if pending, err := k.Inspect(context.Background(), a); err == nil ||
				!pending.ConfirmsWriteBinding(a) || pending.Confirms(a) {
				t.Fatalf("expected the observed writer without application readiness: %+v, %v", pending, err)
			}
		})
	}
}
