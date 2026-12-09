package environment

import "testing"

func TestReopenMarkerPinsTheWholeReservation(t *testing.T) {
	target := ReopenTarget{
		Released: StopTarget{Allocation: Allocation{WorkspaceID: "workspace", MemberID: "owner", Key: "key", Template: "v1"},
			OperationID: "release", Instance: "pod", BindingVersion: "version", Volume: "pvc/pv"},
		OperationID: "reopen", Generation: "2",
	}
	marker, err := target.marker()
	if err != nil || marker == "" {
		t.Fatalf("valid reservation did not produce a marker: %v", err)
	}
	if retry, err := target.marker(); err != nil || retry != marker {
		t.Fatal("identical retry changed the marker")
	}
	for _, mutate := range []func(*ReopenTarget){
		func(r *ReopenTarget) { r.Released.OperationID = "another-release" },
		func(r *ReopenTarget) { r.Released.Instance = "another-pod" },
		func(r *ReopenTarget) { r.Released.BindingVersion = "another-version" },
		func(r *ReopenTarget) { r.Released.Volume = "another-volume" },
		func(r *ReopenTarget) { r.Released.MemberID = "another-owner" },
		func(r *ReopenTarget) { r.OperationID = "another-reopen" },
		func(r *ReopenTarget) { r.Generation = "3" },
	} {
		changed := target
		mutate(&changed)
		if next, err := changed.marker(); err != nil || next == marker {
			t.Fatalf("changed reservation reused the marker: %v", err)
		}
	}
	target.Generation = ""
	if _, err := target.marker(); err == nil {
		t.Fatal("accepted a reopen without a new write reservation")
	}
}
