package workspace

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func TestKubernetesRouteRefresh(t *testing.T) {
	db := workspaceTestDB(t)
	exec := func(q string) {
		t.Helper()
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	exec(Schema)
	exec(`INSERT INTO default_workspace(member_id,workspace_id,operation_id,allocation_key,template,volume,instance,version,target,binding_mismatch_at)
 VALUES('alice','work','open','key','v1','claim/pv','pod','sandbox','http://10.0.0.1:3000',now())`)
	dir := t.TempDir()
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	owner := sha256.Sum256([]byte("alice\x00work\x00key\x00v1"))
	work := sha256.Sum256([]byte("work"))
	fixture := fmt.Sprintf(`#!/bin/sh
shift 7
case "$1:$2:$3" in
get:--raw:/api/v1/namespaces/ns/persistentvolumeclaims/*) echo '{"metadata":{"uid":"claim","labels":{"bento-owner":"%[1]x"}},"spec":{"volumeName":"vol"},"status":{"phase":"Bound"}}';;
get:--raw:/api/v1/persistentvolumes/*) echo '{"metadata":{"uid":"pv"},"spec":{"claimRef":{"uid":"claim","name":"workspace-%[2]x","namespace":"ns"}},"status":{"phase":"Bound"}}';;
get:--raw:/apis/agents.x-k8s.io/v1beta1/namespaces/ns/sandboxes/*) echo '{"metadata":{"uid":"sandbox","labels":{"bento-owner":"%[1]x","bento-pvc":"claim","bento-pv":"pv"}},"spec":{"operatingMode":"Running"},"status":{"conditions":[{"type":"Ready","status":"True"}]}}';;
get:--raw:/api/v1/namespaces/ns/pods/*) echo '{"metadata":{"uid":"'"${POD_ID:-pod}"'","ownerReferences":[{"controller":true,"uid":"sandbox"}]},"spec":{"nodeName":"node","volumes":[{"name":"workspace","persistentVolumeClaim":{"claimName":"workspace-%[2]x"}}],"containers":[{"name":"dsh","image":"dsh","volumeMounts":[{"name":"workspace","mountPath":"/workspace"}]}]},"status":{"phase":"Running","podIP":"10.0.0.2","conditions":[{"type":"Ready","status":"True"}]}}';;
exec:*) case "$*" in *mountinfo*) echo "1 0 0:1 / /workspace ${MOUNT_MODE:-rw} - ext4 /dev/test rw";; *) echo fixture;; esac;;
*) exit 1;;
esac
`, owner[:28], work[:16])
	if err := os.WriteFile(filepath.Join(dir, "kubectl"), []byte(fixture), 0700); err != nil {
		t.Fatal(err)
	}
	s := Service{DB: db, Provider: environment.Kubernetes{Kubeconfig: "fixture", Context: "fixture", Namespace: "ns", Template: "v1", Image: "dsh", AppDomain: "test", Port: 3000}}
	ctx := t.Context()
	stale, err := s.load(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	exec("INSERT INTO bento_member_revocations(member_id) VALUES('alice')")
	if _, ok := s.Ready(ctx, "alice", "work"); ok {
		t.Fatal("refreshed revoked member")
	}
	exec("DELETE FROM bento_member_revocations WHERE member_id='alice'")
	t.Setenv("MOUNT_MODE", "ro")
	if _, ok := s.Ready(ctx, "alice", "work"); ok {
		t.Fatal("accepted read-only mount")
	}
	t.Setenv("MOUNT_MODE", "rw")
	original, err := s.load(ctx, "alice")
	if err != nil || original.bindingMismatchAt == nil || original.target.String != stale.target.String {
		t.Fatal("lost pending binding")
	}
	results := make(chan bool, 2)
	for range 2 {
		go func() {
			b, ready, _, _, _ := s.inspect(ctx, original)
			results <- ready && b.Target == "http://10.0.0.2:3000"
		}()
	}
	first, second := <-results, <-results
	if first == second {
		t.Fatal("expected exactly one winner for original snapshot")
	}
	if b, ok := s.Ready(ctx, "alice", "work"); !ok || b.Target != "http://10.0.0.2:3000" {
		t.Fatal("same Pod route did not recover")
	}
	exec("UPDATE default_workspace SET target='http://10.0.0.3:3000'")
	s.inspect(ctx, stale)
	current, err := s.load(ctx, "alice")
	if err != nil || current.target.String != "http://10.0.0.3:3000" || current.bindingMismatchAt != nil {
		t.Fatal("stale observation changed route")
	}
	for _, change := range []string{"closing=true", "binding_mismatch_at=now()", "version='another'"} {
		exec("UPDATE default_workspace SET " + change)
		if _, ok, _, _, _ := s.inspect(ctx, current); ok {
			t.Fatal("accepted concurrent change", change)
		}
		exec("UPDATE default_workspace SET closing=false,binding_mismatch_at=NULL,version='sandbox'")
	}
	provider := &openTestProvider{visible: true, bindings: map[environment.Allocation]environment.Observation{}}
	if err := provider.Ensure(ctx, current.Allocation); err != nil {
		t.Fatal(err)
	}
	observed := provider.bindings[current.Allocation]
	observed.Instance, observed.Version, observed.Volume, observed.MountedVolume = "pod", "sandbox", "claim/pv", "claim/pv"
	provider.bindings[current.Allocation] = observed
	other := s
	other.Provider = provider
	if _, ok := other.Ready(ctx, "alice", "work"); ok {
		t.Fatal("refreshed another provider")
	}
	exec("UPDATE default_workspace SET binding_mismatch_at=NULL")
	t.Setenv("POD_ID", "replacement")
	if _, ok := s.Ready(ctx, "alice", "work"); ok {
		t.Fatal("accepted replacement")
	}
	current, err = s.load(ctx, "alice")
	if err != nil || current.bindingMismatchAt == nil || current.target.String != "http://10.0.0.3:3000" {
		t.Fatal("lost mismatch")
	}
}
