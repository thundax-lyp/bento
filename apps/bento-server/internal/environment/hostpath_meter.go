package environment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/bits"
	"time"
)

const meterAnnotation = "bento.so/hostpath-meter"
const blockBytes = 4096

// Only publish storage identifiers on the suspended Sandbox. Name commits to
// the complete authorized target and original submission window.
type hostJob struct {
	Name, Operation, Volume, Handle, PV string
	StartedAt                           time.Time
}

func meterJob(r DestructionObservation) hostJob {
	return hostJob{DestructionReceiptName(r), r.Target.OperationID, r.Target.Released.Volume, r.Target.VolumeHandle, r.Target.PVName, r.StartedAt}
}
func (j hostJob) request() DestructionObservation {
	t := DestructionTarget{Driver: "hostpath.csi.k8s.io", OperationID: j.Operation, VolumeHandle: j.Handle, PVName: j.PV}
	t.Released.Volume = j.Volume
	return DestructionObservation{Target: t, StartedAt: j.StartedAt}
}

type hostBaseline struct {
	Job                          hostJob
	Device, Inode                uint64
	Size, Allocated, TargetBytes int64
	Blocks                       []byte
	State                        int64
	Captured                     time.Time
}
type hostRelease struct {
	Job             hostJob
	Event, Baseline string
	Remaining       int64
	ExcludedBytes   int64 `json:",omitempty"`
	At              time.Time
}

func (k Kubernetes) meterRead(ctx context.Context, ns, name string, dst any) (bool, error) {
	var cm evidenceConfigMap
	found, err := k.readEvidence(ctx, ns, name, &cm)
	if err != nil || !found {
		return false, err
	}
	return true, json.Unmarshal([]byte(cm.Data["evidence"]), dst)
}

func (b hostBaseline) valid(j hostJob) bool {
	if b.Job != j || b.Inode == 0 || b.Size <= 0 || b.Size > 4<<30 || b.Size%blockBytes != 0 ||
		int64(len(b.Blocks)) != (b.Size/blockBytes+7)/8 || b.State <= 0 || b.State >= b.Size/blockBytes || b.has(b.State) || b.has(0) {
		return false
	}
	var count int64
	for _, v := range b.Blocks {
		count += int64(bits.OnesCount8(v))
	}
	return b.TargetBytes > 0 && b.TargetBytes == count*blockBytes && b.TargetBytes <= b.Allocated &&
		!b.Captured.Before(j.StartedAt) && !b.Captured.After(time.Now())
}

func (b hostBaseline) digest() string {
	raw, _ := json.Marshal(b)
	return bindingDigest(raw)
}

func (k Kubernetes) meterBaseline(ctx context.Context, ns string, j hostJob) (hostBaseline, error) {
	var b hostBaseline
	ok, err := k.meterRead(ctx, ns, j.Name+"-pre", &b)
	if err != nil {
		return b, err
	}
	if !ok || !b.valid(j) {
		return b, errors.New("waiting for original physical allocation")
	}
	return b, nil
}

func (b hostBaseline) confirms(r hostRelease, c CSIReclamationReceipt, now time.Time) bool {
	return b.valid(r.Job) && c.confirms(b.Job.request(), now) && !b.Captured.After(c.CompletedAt) &&
		r.Event == c.EventID && r.Baseline == b.digest() && r.Remaining >= 0 && r.Remaining <= b.Allocated && r.ExcludedBytes >= 0 && r.ExcludedBytes%blockBytes == 0 && b.Allocated-r.Remaining-b.TargetBytes == r.ExcludedBytes &&
		!r.At.Before(c.CompletedAt) && !r.At.After(now)
}

// The worker cannot write the observer namespace. CSI completion and physical
// release have different immutable receipts so storage can advance first.
func (k Kubernetes) physicalHostPathProbe(ns string) DestructionProbe {
	return func(ctx context.Context, r DestructionObservation) (DestructionEvidence, error) {
		j := meterJob(r)
		e := DestructionEvidence{Target: r.Target, ObservedAt: time.Now().UTC()}
		var c CSIReclamationReceipt
		ok, err := k.meterRead(ctx, ns, j.Name+"-csi", &c)
		if err != nil || !ok {
			return e, err
		}
		if !c.confirms(r, time.Now()) {
			return e, errors.New("mismatched hostpath CSI event")
		}
		e.OnlineDeleted, e.StorageReceipt, e.ObservedAt = true, c, time.Now().UTC()
		var release hostRelease
		ok, err = k.meterRead(ctx, ns, j.Name+"-post", &release)
		if err != nil || !ok {
			return e, err
		}
		b, err := k.meterBaseline(ctx, ns, j)
		if err != nil {
			return e, err
		}
		e.ObservedAt = time.Now().UTC()
		if !b.confirms(release, c, e.ObservedAt) {
			return e, errors.New("mismatched physical release")
		}
		e.CapacityReceipt = CapacityRecoveryReceipt{Basis: HostPathAllocationReleased, PhysicalBytes: b.TargetBytes, CSIEventID: c.EventID, ObservedAt: release.At}
		return e, nil
	}
}

// ObserveHostPathMeters runs under the independent storage identity.
func (k Kubernetes) ObserveHostPathMeters(ctx context.Context, ns, image string) error {
	data, err := k.run(ctx, nil, "get", sandboxResource, "-o", "json")
	if err != nil {
		return err
	}
	var list struct{ Items []fields }
	if err = json.Unmarshal(data, &list); err != nil {
		return err
	}
	var failures []error
	for _, s := range list.Items {
		raw := s.Metadata.Annotations[meterAnnotation]
		if raw == "" || !s.suspended() {
			continue
		}
		var j hostJob
		if json.Unmarshal([]byte(raw), &j) != nil || !jobPattern.MatchString(j.Name) ||
			!uuidPattern.MatchString(j.Handle) || !uuidPattern.MatchString(j.Operation) || !pvPattern.MatchString(j.PV) ||
			j.StartedAt.IsZero() || s.Metadata.Annotations[destructionStartedAnnotation] != j.StartedAt.Format(time.RFC3339Nano) {
			continue
		}
		if err = k.observeMeter(ctx, ns, image, j); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", j.Name, err))
		}
	}
	return errors.Join(failures...)
}
