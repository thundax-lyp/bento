package workspace

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/testfixture"
)

type openKubeObject struct {
	Metadata struct {
		Name, UID       string
		Labels          map[string]string
		OwnerReferences []struct {
			UID        string
			Controller bool
		}
	}
	Spec struct {
		AccessModes []string
		VolumeName  string
		ClaimRef    struct{ Namespace, Name, UID string }
		Volumes     []struct {
			PersistentVolumeClaim struct {
				ClaimName string
				ReadOnly  bool
			}
		}
	}
}

func TestConcurrentDefaultOpenKubernetesHTTP(t *testing.T) {
	config := os.Getenv("BENTO_OPEN_TEST_KUBECONFIG")
	if config == "" {
		t.Skip("requires an isolated BEN-02-02 K3s cluster")
	}
	image := os.Getenv("BENTO_OPEN_TEST_IMAGE")
	if !strings.HasPrefix(image, testfixture.Name(t, "ben0202")+"-") || os.Getenv("BENTO_WORKSPACE_TEST_DATABASE_URL") == "" {
		t.Fatal("explicit test image and dedicated PostgreSQL required")
	}
	namespace := "bento-open-test-" + strings.ToLower(rand.Text())
	run := func(ctx context.Context, args ...string) []byte {
		t.Helper()
		cmd := exec.CommandContext(ctx, "kubectl", append([]string{"--kubeconfig", config,
			"--context", "default", "-n", namespace, "--request-timeout=15s"}, args...)...)
		data, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("kubectl %s: %v (%s)", args[0], err, data)
		}
		return data
	}
	ctx := t.Context()
	if nodes := strings.TrimSpace(string(run(ctx, "get", "nodes", "-o", "name"))); nodes != "node/"+testfixture.Name(t, "ben0202") {
		t.Fatal("the kubeconfig must point to the single-node BEN-02-02 test cluster")
	}
	run(ctx, "create", "namespace", namespace)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 75*time.Second)
		defer cancel()
		run(ctx, "delete", "namespace", namespace, "--timeout=60s")
	})

	read := func(ctx context.Context, resource string) []openKubeObject {
		t.Helper()
		var list struct{ Items []openKubeObject }
		if err := json.Unmarshal(run(ctx, "get", resource, "-o", "json"), &list); err != nil {
			t.Fatal(err)
		}
		return list.Items
	}
	provider := environment.Kubernetes{Kubeconfig: config, Context: "default", Namespace: namespace,
		Template: "open-test", Image: image, StorageClass: "bento-open-rwop", Capacity: "1Gi", AppDomain: "example.test", Port: 3080}
	var previous map[string][4]string
	verifyOpenHTTP(t, provider, func() {}, func(ctx context.Context, state []record) {
		pods := read(ctx, "pods")
		sandboxes := read(ctx, "sandboxes.agents.x-k8s.io")
		claims := read(ctx, "persistentvolumeclaims")
		var volumes []openKubeObject
		for _, pv := range read(ctx, "persistentvolumes") {
			if pv.Spec.ClaimRef.Namespace == namespace {
				volumes = append(volumes, pv)
			}
		}
		if len(claims) != 2 || len(volumes) != 2 || len(sandboxes) != 2 || len(pods) != 2 {
			t.Fatalf("backend counts: PVC=%d PV=%d Sandbox=%d Pods=%d", len(claims), len(volumes), len(sandboxes), len(pods))
		}
		uid := func(objects []openKubeObject, want string) openKubeObject {
			t.Helper()
			for _, o := range objects {
				if o.Metadata.UID == want {
					return o
				}
			}
			t.Fatalf("backend missing persisted UID %q", want)
			return openKubeObject{}
		}
		snapshot := make(map[string][4]string)
		for _, r := range state {
			ids := strings.Split(r.volume.String, "/")
			if len(ids) != 2 {
				t.Fatalf("unexpected persisted volume reference for %s", r.MemberID)
			}
			claim, volume := uid(claims, ids[0]), uid(volumes, ids[1])
			pod, sandbox := uid(pods, r.instance.String), uid(sandboxes, r.version.String)
			owner := sha256.Sum256([]byte(strings.Join([]string{r.MemberID, r.WorkspaceID, r.Key, r.Template}, "\x00")))
			ref := volume.Spec.ClaimRef
			refs := pod.Metadata.OwnerReferences
			if ref.UID != ids[0] || ref.Name != claim.Metadata.Name || claim.Spec.VolumeName != volume.Metadata.Name ||
				claim.Metadata.Labels["bento-owner"] != fmt.Sprintf("%x", owner[:28]) ||
				sandbox.Metadata.Labels["bento-owner"] != claim.Metadata.Labels["bento-owner"] ||
				len(claim.Spec.AccessModes) != 1 || claim.Spec.AccessModes[0] != "ReadWriteOncePod" ||
				len(refs) != 1 || refs[0].UID != sandbox.Metadata.UID || !refs[0].Controller {
				t.Fatalf("Kubernetes ownership or RWOP binding does not match for %s", r.MemberID)
			}
			writers := 0
			for _, p := range pods {
				for _, v := range p.Spec.Volumes {
					if v.PersistentVolumeClaim.ClaimName == claim.Metadata.Name && !v.PersistentVolumeClaim.ReadOnly {
						writers++
					}
				}
			}
			if writers != 1 {
				t.Fatalf("Workspace %s has %d writer Pods", r.WorkspaceID, writers)
			}
			observation, err := provider.Inspect(ctx, r.Allocation)
			if err != nil {
				t.Fatal(err)
			}
			matchOpenBinding(t, r, observation)
			snapshot[r.MemberID] = [4]string{ids[0], ids[1], sandbox.Metadata.UID, pod.Metadata.UID}
			if previous == nil {
				run(ctx, "exec", pod.Metadata.Name, "-c", "dsh", "--", "sh", "-ec",
					"printf %s \"$1\" > /workspace/ben0202-proof", "sh", r.MemberID)
			} else if previous[r.MemberID] != snapshot[r.MemberID] ||
				string(run(ctx, "exec", pod.Metadata.Name, "-c", "dsh", "--", "cat", "/workspace/ben0202-proof")) != r.MemberID {
				t.Fatalf("replay changed backend UIDs or writer data for %s", r.MemberID)
			}
		}
		previous = snapshot
		t.Logf("independently verified %d PVCs, %d PVs, %d Sandboxes, %d Pods and one RWOP writer per member",
			len(claims), len(volumes), len(sandboxes), len(pods))
	})
}
