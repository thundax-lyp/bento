package environment

import (
	"context"
	"encoding/json"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

// The observer has write access to a separate evidence namespace. A replacement
// Pod, an exclusive lock or a detached VolumeAttachment alone is insufficient.
type replacementTarget struct {
	Namespace, Workspace, Version, Volume, Handle, Previous, Next string
}

type replacementReceipt struct {
	Target                                   replacementTarget
	ObservedAt                               time.Time
	RuntimeExited, Unmounted, ExclusiveOwner bool
}

func (r replacementReceipt) valid(t replacementTarget, now time.Time, age time.Duration) bool {
	return r.Target == t && t.Previous != "" && t.Next != "" && t.Next != t.Previous &&
		t.Handle != "" && t.Workspace != "" && t.Namespace != "" && t.Version != "" && t.Volume != "" &&
		r.RuntimeExited && r.Unmounted && r.ExclusiveOwner && !r.ObservedAt.After(now) && now.Sub(r.ObservedAt) <= age
}

func (k Kubernetes) ConfirmReplacement(ctx context.Context, o Observation, previous string) bool {
	if k.ReplacementNamespace == "" || k.ReplacementNamespace == k.Namespace {
		return false
	}
	claim, _, owner := names(o.Allocation)
	uid, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil || uid+"/"+pv.Metadata.UID != o.Volume || pv.Spec.CSI.Driver != "rbd.csi.ceph.com" || pv.Spec.PersistentVolumeReclaimPolicy != "Retain" {
		return false
	}
	t := replacementTarget{k.Namespace, o.Allocation.WorkspaceID, o.Version, o.Volume, pv.Spec.CSI.VolumeHandle, previous, o.Instance}
	raw, _ := json.Marshal(t)
	name := "replacement-" + bindingDigest(raw)[:48]
	data, err := k.run(ctx, nil, "get", "configmap", name, "-n", k.ReplacementNamespace, "-o", "json")
	var cm struct {
		Data      map[string]string
		Immutable bool
	}
	var r replacementReceipt
	return err == nil && json.Unmarshal(data, &cm) == nil && cm.Immutable && json.Unmarshal([]byte(cm.Data["evidence"]), &r) == nil && r.valid(t, time.Now(), k.Timeouts.Get(config.FenceAge))
}

// RBDQuarantine is attested by the independent storage observer. The two
// surviving peers must keep the barrier through reboots until verified cleanup.
// Ceph's expiring blocklist and auth deletion by themselves do not qualify.
type RBDQuarantine struct {
	Client                                                                            string
	Peers                                                                             [2]string
	Epoch                                                                             uint64
	CredentialRevoked, PersistentBarrier, NoWatchers, OldLockRemoved, QuorumConfirmed bool
}

func (e FenceEvidence) hasQuarantine(t FenceTarget) bool {
	q := e.Quarantine
	return q != nil && !e.RuntimeStopped && e.Source == "rbd-peer-quarantine-v1" &&
		t.Driver == "rbd.csi.ceph.com" && t.VolumeHandle != "" && t.Node != "" && t.NodeUID != "" &&
		q.Client != "" && q.Epoch > 0 && q.Peers[0] != "" && q.Peers[1] != "" && q.Peers[0] != q.Peers[1] &&
		q.Peers[0] != t.Node && q.Peers[1] != t.Node && q.CredentialRevoked && q.PersistentBarrier &&
		q.NoWatchers && q.OldLockRemoved && q.QuorumConfirmed
}
