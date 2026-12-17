package environment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKubernetesBindingMismatchLeavesSameNameClaimUntouched(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	write := func(name string, data []byte, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), data, mode); err != nil {
			t.Fatal(err)
		}
	}
	writeObject := func(name string, value object) {
		t.Helper()
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		write(name+".json", data, 0600)
	}
	write("calls", nil, 0600)
	write("kubectl", []byte(`#!/bin/sh
shift 7
root=$(dirname "$0")
printf '%s\n' "$1 $2 $3" >> "$root/calls"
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
exec cat "$root/$2-$3.json"
`), 0700)
	a := Allocation{WorkspaceID: "fixture-workspace", MemberID: "fixture-member", Key: "fixture-allocation", Template: "fixture"}
	claim, sandbox, owner := names(a)
	k := Kubernetes{Kubeconfig: "fixture", Context: "fixture", Namespace: "fixture", Template: a.Template}
	stopped := StopTarget{Allocation: a, OperationID: "original-stop", Instance: "original-pod", BindingVersion: "original-sandbox", Volume: "original-claim/original-pv"}
	raw, err := json.Marshal(stopCheckpoint{
		Operation: stopped.OperationID, Instance: stopped.Instance, NodeUID: "node", Driver: "fixture-csi",
		VolumeHandle: "original-handle", RequestedAt: time.Now().Add(-time.Minute),
	})
	if err != nil {
		t.Fatal(err)
	}
	writeObject(sandboxResource+"-"+sandbox, object{
		"metadata": object{"uid": stopped.BindingVersion, "generation": 1,
			"labels":      object{"bento-owner": owner, "bento-pvc": "original-claim", "bento-pv": "original-pv"},
			"annotations": object{stopAnnotation: string(raw), releasedAnnotation: bindingDigest(raw)},
		},
		"spec": object{"operatingMode": "Suspended"},
		"status": object{"conditions": []object{
			{"type": "Suspended", "status": "True", "reason": "PodTerminated", "observedGeneration": 1},
		}},
	})
	pvc := func(claimOwner string) {
		writeObject("pvc-"+claim, object{
			"metadata": object{"uid": "replacement-claim", "labels": object{"bento-owner": claimOwner}},
			"spec":     object{"volumeName": "fixture-pv"}, "status": object{"phase": "Bound"},
		})
	}
	pvc("other-member")
	ctx := t.Context()
	if _, err := k.Inspect(ctx, a); !errors.Is(err, ErrBindingMismatch) {
		t.Fatalf("foreign claim observation: %v", err)
	}
	pvc(owner)
	writeObject("pv-fixture-pv", object{
		"metadata": object{"uid": "replacement-pv", "name": "fixture-pv"},
		"spec": object{
			"claimRef": object{"name": claim, "namespace": k.Namespace, "uid": "replacement-claim"},
			"csi":      object{"driver": "fixture-csi", "volumeHandle": "replacement-handle"},
		},
		"status": object{"phase": "Bound"},
	})
	if _, err := k.Stop(ctx, stopped); err == nil || !strings.Contains(err.Error(), "original Workspace volume changed") {
		t.Fatalf("stop did not reject replacement PVC/PV: %v", err)
	}
	claimFile := filepath.Join(dir, "pvc-"+claim+".json")
	before, err := os.ReadFile(claimFile)
	if err != nil {
		t.Fatal(err)
	}
	d := KubernetesDestroyer{Provider: k, Deleter: k, Probe: func(_ context.Context, _ DestructionObservation) (DestructionEvidence, error) {
		t.Error("must not look for deletion receipts for a replaced claim")
		return DestructionEvidence{}, nil
	}}
	if _, err := d.PrepareDestruction(ctx, stopped, "destroy"); err == nil {
		t.Fatal("pinned the replacement as a destruction target")
	}
	result, err := d.Destroy(ctx, DestructionTarget{
		Released: stopped, OperationID: "destroy", PVName: "fixture-pv",
		Driver: "fixture-csi", VolumeHandle: "original-handle", DSHHome: dshWorkspaceHome, RetrievalsDrained: true,
	})
	if err == nil || !strings.Contains(err.Error(), "original PVC identity changed") || result.OnlineDeletion != DestructionPending {
		t.Fatalf("destruction accepted replacement: %+v, %v", result, err)
	}
	calls, err := os.ReadFile(filepath.Join(dir, "calls"))
	if err != nil {
		t.Fatal(err)
	}
	for _, call := range strings.Split(strings.TrimSpace(string(calls)), "\n") {
		if !strings.HasPrefix(call, "get ") {
			t.Fatalf("issued a mutating command: %s", call)
		}
	}
	if after, err := os.ReadFile(claimFile); err != nil || !bytes.Equal(before, after) {
		t.Fatalf("replacement claim was changed: %v", err)
	}
}
