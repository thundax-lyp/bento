package environment

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
)

const (
	reopenAnnotation   = "bento.so/reopen"
	releasedAnnotation = "bento.so/released"
)

// ReopenTarget comes from a durable write reservation. Released must be the
// exact StopTarget the caller recorded as released before reserving Generation.
// The original Allocation locates the same Sandbox and persistent volume.
type ReopenTarget struct {
	Released                StopTarget
	OperationID, Generation string
}

// ReopenProvider advances a reserved reopen. The caller retries the same target
// and may publish only a confirmed observation committed to that reservation.
type ReopenProvider interface {
	Reopen(context.Context, ReopenTarget) (Observation, error)
}

func (r ReopenTarget) marker() (string, error) {
	if r.OperationID == "" || r.OperationID == r.Released.OperationID || r.Generation == "" ||
		r.Released.OperationID == "" || r.Released.Instance == "" || r.Released.BindingVersion == "" ||
		r.Released.Key == "" || r.Released.Volume == "" {
		return "", errors.New("incomplete write reservation")
	}
	data, err := json.Marshal(r)
	if err != nil {
		return "", err
	}
	return bindingDigest(data), nil
}

func bindingDigest(data []byte) string {
	hash := sha256.Sum256(data)
	return hex.EncodeToString(hash[:])
}

func (f fields) bindingVersion() string {
	if marker := f.Metadata.Annotations[reopenAnnotation]; marker != "" {
		return f.Metadata.UID + "/" + marker
	}
	return f.Metadata.UID
}

func (k Kubernetes) Reopen(ctx context.Context, target ReopenTarget) (Observation, error) {
	marker, err := target.marker()
	if err != nil {
		return Observation{}, err
	}
	previous := target.Released
	if previous.Template == "" || previous.Template != k.Template {
		return Observation{}, errors.New("original sandbox template does not match")
	}
	claim, name, owner := names(previous.Allocation)
	claimUID, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil {
		return Observation{}, err
	}
	if claimUID+"/"+pv.Metadata.UID != previous.Volume {
		return Observation{}, errors.New("original Workspace volume changed")
	}
	sandbox, err := k.get(ctx, sandboxResource, name)
	if err != nil {
		return Observation{}, err
	}
	if !matches(sandbox, owner, claimUID, pv.Metadata.UID) {
		return Observation{}, errors.New("original Sandbox volume binding changed")
	}
	if _, destroying := sandbox.Metadata.Annotations[destructionAnnotation]; destroying {
		return Observation{}, errors.New("original Sandbox is pinned for destruction")
	}
	if sandbox.Metadata.Annotations[reopenAnnotation] == marker {
		return k.inspectReopened(ctx, target, sandbox.Metadata.UID+"/"+marker)
	}
	if sandbox.bindingVersion() != previous.BindingVersion || !sandbox.suspended() {
		return Observation{}, errors.New("original Sandbox is not suspended for this reservation")
	}
	var stopped stopCheckpoint
	raw := sandbox.Metadata.Annotations[stopAnnotation]
	if json.Unmarshal([]byte(raw), &stopped) != nil || stopped.Operation != previous.OperationID ||
		stopped.Instance != previous.Instance || stopped.Driver == "" || stopped.Driver != pv.Spec.CSI.Driver ||
		stopped.VolumeHandle == "" || stopped.VolumeHandle != pv.Spec.CSI.VolumeHandle ||
		stopped.NodeUID == "" || stopped.RequestedAt.IsZero() {
		return Observation{}, errors.New("write reservation does not match the confirmed stop target")
	}
	if release := sandbox.Metadata.Annotations[releasedAnnotation]; release != bindingDigest([]byte(raw)) {
		if release != "" {
			return Observation{}, errors.New("release marker does not match the stop checkpoint")
		}
		// Older stops may lack the marker. Recheck the same stopped binding
		// through the trusted probe before a subsequent call can advance it.
		state, err := k.Stop(ctx, previous)
		if err != nil {
			return Observation{}, err
		}
		if state != StopReleased {
			return Observation{}, errors.New("old write binding is not confirmed released")
		}
		return Observation{}, nil
	}
	// Consume the stop checkpoint and mark the successor in the same API update.
	err = k.patchSandbox(ctx, name, sandbox,
		object{"op": "test", "path": "/metadata/annotations/bento.so~1stop", "value": raw},
		object{"op": "remove", "path": "/metadata/annotations/bento.so~1stop"},
		object{"op": "remove", "path": "/metadata/annotations/bento.so~1released"},
		object{"op": "add", "path": "/metadata/annotations/bento.so~1reopen", "value": marker},
		object{"op": "replace", "path": "/spec/operatingMode", "value": "Running"},
	)
	return Observation{}, err
}

func (k Kubernetes) inspectReopened(ctx context.Context, target ReopenTarget, version string) (Observation, error) {
	o, err := k.Inspect(ctx, target.Released.Allocation)
	if err != nil {
		return Observation{}, err
	}
	if o.Version != version || o.Instance == target.Released.Instance || o.Volume != target.Released.Volume {
		return Observation{}, errors.New("observed environment does not match the reserved write binding")
	}
	return o, nil
}
