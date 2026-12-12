package environment

import (
	"context"
	"errors"
)

var ErrBindingMismatch = errors.New("environment binding does not match the original allocation")

// Allocation identifies the original storage and environment request across retries.
type Allocation struct {
	WorkspaceID, MemberID, Key, Template string
}

// Binding carries a private upstream target and a credential-free public AppURL.
// Version is opaque and changes when a new writer resumes the Sandbox.
type Binding struct {
	Instance, Version, Target, AppURL, LaunchToken string
}

type Observation struct {
	Binding
	Allocation            Allocation
	Volume, MountedVolume string
	DSHReady              bool
}

// Provider verifies ownership of Volume and identifies the actual mounted volume
// independently of the requested mount. Ensure is idempotent by Allocation.Key.
type Provider interface {
	Ensure(context.Context, Allocation) error
	Inspect(context.Context, Allocation) (Observation, error)
}

// CloseCapabilities declares which member-facing close operations a provider accepts.
type CloseCapabilities struct {
	Stop    bool `json:"stop"`
	Release bool `json:"release"`
}

type CloseCapabilityProvider interface {
	CloseCapabilities() CloseCapabilities
}

// StopBindingInspector can identify the potential writer without requiring an accessible app.
type StopBindingInspector interface {
	InspectStopBinding(context.Context, Allocation) (Observation, error)
}

func (o Observation) ConfirmsWriteBinding(a Allocation) bool {
	return o.Allocation == a && o.Volume != "" && o.Volume == o.MountedVolume &&
		o.Instance != "" && o.Version != ""
}

func (o Observation) Confirms(a Allocation) bool {
	return o.ConfirmsWriteBinding(a) && o.DSHReady && o.Target != "" && o.AppURL != ""
}
