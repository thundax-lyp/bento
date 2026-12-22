package environment

import (
	"testing"
	"time"
)

func TestReplacementReceipt(t *testing.T) {
	now := time.Now()
	target := replacementTarget{"ns", "workspace", "version", "claim/pv", "handle", "old", "new"}
	good := replacementReceipt{target, now, true, true, true}
	if !good.valid(target, now, 30*time.Second) {
		t.Fatal("valid observation rejected")
	}
	for _, change := range []func(*replacementReceipt){
		func(r *replacementReceipt) { r.Target.Next = "other" },
		func(r *replacementReceipt) { r.Target.Previous = "other" },
		func(r *replacementReceipt) { r.Target.Namespace = "other" },
		func(r *replacementReceipt) { r.Target.Workspace = "other" },
		func(r *replacementReceipt) { r.Target.Handle = "other" },
		func(r *replacementReceipt) { r.Target.Volume = "other" },
		func(r *replacementReceipt) { r.Target.Version = "other" },
		func(r *replacementReceipt) { r.RuntimeExited = false },
		func(r *replacementReceipt) { r.Unmounted = false },
		func(r *replacementReceipt) { r.ExclusiveOwner = false },
		func(r *replacementReceipt) { r.ObservedAt = now.Add(time.Second) },
		func(r *replacementReceipt) { r.ObservedAt = now.Add(-31 * time.Second) },
	} {
		r := good
		change(&r)
		if r.valid(target, now, 30*time.Second) {
			t.Fatalf("invalid receipt accepted: %+v", r)
		}
	}
}

func TestStorageOnlyQuarantine(t *testing.T) {
	now := time.Now()
	target := FenceTarget{Node: "old", NodeUID: "uid", Driver: "rbd.csi.ceph.com", VolumeHandle: "handle", RequestedAt: now.Add(-time.Minute)}
	proof := RBDQuarantine{Client: "address/nonce", Peers: [2]string{"a", "b"}, Epoch: 7, CredentialRevoked: true, PersistentBarrier: true, NoWatchers: true, OldLockRemoved: true, QuorumConfirmed: true}
	e := FenceEvidence{Target: target, StorageFenced: true, Source: "rbd-peer-quarantine-v1", StorageObservedAt: now, ObservedAt: now, Quarantine: &proof}
	if !e.auditableReceipt(target, now, time.Second) {
		t.Fatal("complete dedicated storage evidence rejected")
	}
	for _, change := range []func(*RBDQuarantine){
		func(q *RBDQuarantine) { q.Client = "" },
		func(q *RBDQuarantine) { q.Peers[1] = "a" },
		func(q *RBDQuarantine) { q.Peers[0] = "old" },
		func(q *RBDQuarantine) { q.Epoch = 0 },
		func(q *RBDQuarantine) { q.CredentialRevoked = false },
		func(q *RBDQuarantine) { q.PersistentBarrier = false },
		func(q *RBDQuarantine) { q.NoWatchers = false },
		func(q *RBDQuarantine) { q.OldLockRemoved = false },
		func(q *RBDQuarantine) { q.QuorumConfirmed = false },
	} {
		q := proof
		change(&q)
		e.Quarantine = &q
		if e.auditableReceipt(target, now, time.Second) {
			t.Fatal("partial isolation accepted")
		}
	}
	e.Quarantine = &proof
	target.Driver = longhornDriver
	e.Target = target
	if e.auditableReceipt(target, now, time.Second) {
		t.Fatal("foreign storage driver accepted")
	}
}
