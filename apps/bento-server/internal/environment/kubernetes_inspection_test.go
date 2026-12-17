package environment

import "testing"

func TestLaunchCredentialIsScopedToContainerGeneration(t *testing.T) {
	k := Kubernetes{}
	k.ShareConcurrentInspections()
	allocation := Allocation{WorkspaceID: "workspace", Key: "allocation"}
	original := containerGeneration{podUID: "pod", containerID: "containerd://first"}
	k.inspections.rememberToken(allocation, original, "first-token")

	if token := k.inspections.findToken(allocation, original); token != "first-token" {
		t.Fatal("token from the same container generation was not reused")
	}
	for _, replacement := range []containerGeneration{
		{podUID: "pod", containerID: "containerd://restarted"},
		{podUID: "new-pod", containerID: "containerd://first"},
		{podUID: "pod"},
	} {
		if k.inspections.findToken(allocation, replacement) != "" {
			t.Fatal("token was reused without the original container generation")
		}
	}
	if k.inspections.findToken(Allocation{WorkspaceID: "other"}, original) != "" {
		t.Fatal("token was reused across allocations")
	}
}
