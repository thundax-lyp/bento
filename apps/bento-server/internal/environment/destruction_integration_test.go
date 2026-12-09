package environment

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestKubernetesDestroyWithLocalCSI(t *testing.T) {
	config, node := os.Getenv("BENTO_DESTRUCTION_TEST_KUBECONFIG"), os.Getenv("BENTO_STOP_TEST_NODE")
	if config == "" || node == "" {
		t.Skip("requires an isolated disposable K3s cluster and HostPath CSI")
	}
	namespace := os.Getenv("BENTO_DESTRUCTION_TEST_NAMESPACE")
	if !strings.HasPrefix(namespace, "bento-destruction-test-") {
		t.Fatal("an explicit isolated destruction test namespace is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	defer cancel()
	k := Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "destroy-test", Image: "bento-l2-kube-fixture:1", StorageClass: "bento-destroy-rwop",
		Capacity: "1Gi", AppDomain: "apps.example", Port: 3080}
	wait := func(check func() bool) {
		t.Helper()
		for !check() {
			select {
			case <-ctx.Done():
				t.Fatal("isolated destruction verification timed out")
			case <-time.After(time.Second):
			}
		}
	}
	run := func(args ...string) []byte {
		t.Helper()
		data, err := k.run(ctx, nil, args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return data
	}
	prepare := func(member string) (Allocation, Observation) {
		t.Helper()
		id := member + "-" + fmt.Sprint(time.Now().UnixNano())
		a := Allocation{WorkspaceID: id, MemberID: member, Key: id, Template: k.Template}
		var o Observation
		wait(func() bool {
			_ = k.Ensure(ctx, a)
			o, _ = k.Inspect(ctx, a)
			return o.Confirms(a)
		})
		return a, o
	}
	a, o := prepare("target")
	control, _ := prepare("control")
	claim, name, owner := names(a)
	_, controlName, _ := names(control)
	run("exec", name, "--", "sh", "-ec", `mkdir -p /workspace/.dsh/attachments
for file in /workspace/document /workspace/.dsh/history /workspace/.dsh/attachments/file /workspace/.dsh/config; do
  printf '%s' proof > "$file"
done`)
	run("exec", controlName, "--", "sh", "-ec", "printf control-proof > /workspace/document")
	_, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil {
		t.Fatal(err)
	}
	handle := pv.Spec.CSI.VolumeHandle
	if handle == "" || strings.Contains(handle, "/") || handle == "." || handle == ".." {
		t.Fatal("unexpected HostPath handle")
	}
	path := "/csi-data-dir/" + handle
	csi := func(args ...string) []string {
		return append([]string{"-n", "default", "exec", "csi-hostpathplugin-0", "-c", "hostpath", "--"}, args...)
	}
	for _, file := range []string{"document", ".dsh/history", ".dsh/attachments/file", ".dsh/config"} {
		if string(run(csi("cat", path+"/"+file)...)) != "proof" {
			t.Fatalf("expected on-disk test file %s", file)
		}
	}
	stop := StopTarget{a, "stop-for-destruction", o.Instance, o.Version, o.Volume}
	target := DestructionTarget{Released: stop, OperationID: "destroy", PVName: pv.Metadata.Name,
		Driver: pv.Spec.CSI.Driver, VolumeHandle: handle, DSHHome: dshWorkspaceHome, RetrievalsDrained: true}
	probe := func(ctx context.Context, target DestructionTarget) (DestructionEvidence, error) {
		_, err := k.run(ctx, nil, csi("test", "!", "-e", path)...)
		return DestructionEvidence{Target: target, ObservedAt: time.Now(), OnlineDeleted: err == nil}, err
	}
	d := KubernetesDestroyer{Provider: k, Deleter: k, Probe: probe}
	reject := func(d KubernetesDestroyer, target DestructionTarget) {
		t.Helper()
		if result, err := d.Destroy(ctx, target); err == nil || result.OnlineDeletion != DestructionPending {
			t.Fatalf("unsafe destruction was allowed: %+v %v", result, err)
		}
	}
	reject(d, target)
	wait(func() bool {
		_, _ = k.Stop(ctx, stop)
		sandbox, err := k.get(ctx, sandboxResource, name)
		return err == nil && sandbox.suspended()
	})
	reject(d, target)
	k.ProbeFence = func(ctx context.Context, fence FenceTarget) (FenceEvidence, error) {
		return localFence(ctx, k, node, fence)
	}
	wait(func() bool {
		released, err := k.Stop(ctx, stop)
		return released == StopReleased && err == nil
	})
	for _, mutate := range []func(*DestructionTarget){
		func(t *DestructionTarget) { t.RetrievalsDrained = false },
		func(t *DestructionTarget) { t.Released.Volume = "replacement/" + pv.Metadata.UID },
		func(t *DestructionTarget) { t.Released.BindingVersion = "different" },
		func(t *DestructionTarget) { t.DSHHome = "/somewhere-else" },
	} {
		wrong := target
		mutate(&wrong)
		reject(d, wrong)
	}
	missing := d
	missing.Probe = nil
	reject(missing, target)
	run("run", "reader", "--image="+k.Image, "--restart=Never",
		"--overrides", fmt.Sprintf(`{"spec":{"volumes":[{"name":"workspace","persistentVolumeClaim":{"claimName":%q,"readOnly":true}}],"containers":[{"name":"reader","image":%q,"command":["sleep","120"],"volumeMounts":[{"name":"workspace","mountPath":"/workspace","readOnly":true}]}]}}`, claim, k.Image))
	reject(d, target)
	run("delete", "pod", "reader")
	run("patch", "pv", target.PVName, "--type=merge", "-p", `{"spec":{"persistentVolumeReclaimPolicy":"Retain"}}`)
	reject(d, target)
	run("patch", "pv", target.PVName, "--type=merge", "-p", `{"spec":{"persistentVolumeReclaimPolicy":"Delete"}}`)
	// A namespaced delete-only identity cannot delete the control claim or PV.
	run("create", "serviceaccount", "destruction-test")
	run("create", "role", "destruction-test", "--verb=delete", "--resource=persistentvolumeclaims", "--resource-name="+claim)
	run("create", "rolebinding", "destruction-test", "--role=destruction-test", "--serviceaccount="+k.Namespace+":destruction-test")
	mint := exec.CommandContext(ctx, "kubectl", "--kubeconfig", config, "-n", k.Namespace, "create", "token", "destruction-test", "--duration=10m")
	token, err := mint.Output()
	if err != nil {
		t.Fatal(err)
	}
	kubeconfig := run("config", "view", "--minify", "--flatten", "--raw", "-o", "json")
	d.Deleter.Kubeconfig = isolatedTokenConfig(t, kubeconfig, strings.TrimSpace(string(token)))
	run("patch", "pvc", claim, "--type=json", "-p",
		`[{"op":"add","path":"/metadata/finalizers/-","value":"bento.so/test-delay"}]`)
	first, err := d.Destroy(ctx, target)
	if err != nil || first.OnlineDeletion != DestructionPending {
		t.Fatalf("delete submission was not pending: %+v %v", first, err)
	}
	partial, err := d.Destroy(ctx, target)
	if err != nil || partial != first {
		t.Fatalf("terminating PVC did not remain pending on retry: %+v %v", partial, err)
	}
	current, err := k.get(ctx, "pvc", claim)
	if err != nil || current.Metadata.DeletionTimestamp == nil {
		t.Fatalf("original PVC is not terminating: %v", err)
	}
	for i, finalizer := range current.Metadata.Finalizers {
		if finalizer == "bento.so/test-delay" {
			path := fmt.Sprintf("/metadata/finalizers/%d", i)
			run("patch", "pvc", claim, "--type=json", "-p", fmt.Sprintf(
				`[{"op":"test","path":%q,"value":"bento.so/test-delay"},{"op":"remove","path":%q}]`, path, path))
		}
	}
	wait(func() bool {
		result, _ := d.Destroy(ctx, target)
		return result == (DestructionResult{DestructionConfirmed, DestructionPending, DestructionUnobserved})
	})
	t.Log("terminating PVC stayed pending on retry, then the original PVC/PV and HostPath data were removed")
	stale := d
	stale.Probe = func(context.Context, DestructionTarget) (DestructionEvidence, error) {
		return DestructionEvidence{Target: target, ObservedAt: time.Now().Add(-time.Minute), OnlineDeleted: true}, nil
	}
	reject(stale, target)
	if err := k.create(ctx, "v1", "PersistentVolumeClaim", claim, map[string]string{"bento-owner": owner}, object{
		"storageClassName": k.StorageClass, "accessModes": []string{"ReadWriteOncePod"},
		"resources": object{"requests": object{"storage": k.Capacity}},
	}); err != nil {
		t.Fatal(err)
	}
	wait(func() bool {
		uid, nextPV, err := k.boundVolume(ctx, claim, owner)
		return err == nil && uid+"/"+nextPV.Metadata.UID != o.Volume
	})
	reject(d, target)
	if _, _, err := k.boundVolume(ctx, claim, owner); err != nil {
		t.Fatal("same-name PVC was damaged:", err)
	}
	if string(run("exec", controlName, "--", "cat", "/workspace/document")) != "control-proof" {
		t.Fatal("the second account's file changed")
	}
	t.Log("same-name replacement stayed bound and the second account read its unchanged file")
}

func isolatedTokenConfig(t *testing.T, data []byte, token string) string {
	t.Helper()
	var config struct {
		Clusters, Contexts []object
		CurrentContext     string `json:"current-context"`
	}
	if err := json.Unmarshal(data, &config); err != nil || len(config.Contexts) != 1 || len(config.Clusters) != 1 || token == "" {
		t.Fatal("invalid isolated kubeconfig input")
	}
	context, ok := config.Contexts[0]["context"].(map[string]any)
	if !ok {
		t.Fatal("invalid context")
	}
	context["user"] = "destruction-test"
	data, err := json.Marshal(object{
		"apiVersion": "v1", "kind": "Config", "clusters": config.Clusters,
		"contexts": config.Contexts, "current-context": config.CurrentContext,
		"users": []object{{"name": "destruction-test", "user": object{"token": token}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "destruction-config")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	return path
}
