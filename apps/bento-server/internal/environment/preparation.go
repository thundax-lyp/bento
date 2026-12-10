package environment

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"strings"
)

// PreparationFailure is an allowlisted public classification. Provider details
// such as event text, resource names and API error messages stay private.
type PreparationFailure string

const (
	BackendRejected      PreparationFailure = "backend_rejected"
	InsufficientCapacity PreparationFailure = "insufficient_capacity"
	VolumeMountFailed    PreparationFailure = "volume_mount_failed"
	DSHStartupFailed     PreparationFailure = "dsh_startup_failed"
)

func (f PreparationFailure) Error() string { return string(f) }

func PreparationStage(err error) PreparationFailure {
	var stage PreparationFailure
	if errors.As(err, &stage) {
		switch stage {
		case BackendRejected, InsufficientCapacity, VolumeMountFailed, DSHStartupFailed:
			return stage
		}
	}
	return ""
}

func createFailure(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		// kubectl prints API Status reasons with this prefix. Leave transport,
		// overload and AlreadyExists errors to allocation reconciliation.
		reason, _, _ := strings.Cut(strings.TrimSpace(string(exit.Stderr)), ":")
		switch reason {
		case "Error from server (Forbidden)", "Error from server (Unauthorized)",
			"Error from server (Invalid)", "Error from server (BadRequest)":
			return BackendRejected
		}
	}
	return err
}

func (k Kubernetes) warningStage(ctx context.Context, uid string, classify func(string, string) PreparationFailure) PreparationFailure {
	if uid == "" {
		return ""
	}
	data, err := k.run(ctx, nil, "get", "events", "--field-selector", "involvedObject.uid="+uid+",type=Warning", "-o", "json")
	if err != nil {
		return ""
	}
	var list struct {
		Items []struct {
			Type, Reason, Message string
			InvolvedObject        struct{ UID string }
		}
	}
	if json.Unmarshal(data, &list) != nil {
		return ""
	}
	for _, event := range list.Items {
		if event.InvolvedObject.UID == uid && event.Type == "Warning" {
			if stage := classify(event.Reason, event.Message); stage != "" {
				return stage
			}
		}
	}
	return ""
}

type pendingClaim struct{ uid string }

func (pendingClaim) Error() string { return "workspace PVC binding not confirmed" }

func (k Kubernetes) pendingVolume(ctx context.Context, uid string) PreparationFailure {
	return k.warningStage(ctx, uid, func(reason, message string) PreparationFailure {
		message = strings.ToLower(message)
		if reason == "ProvisioningFailed" && (strings.Contains(message, "resourceexhausted") ||
			strings.Contains(message, "insufficient capacity") || strings.Contains(message, "no space left")) {
			return InsufficientCapacity
		}
		return ""
	})
}

func (k Kubernetes) podPreparation(ctx context.Context, pod fields) PreparationFailure {
	started := false
	for _, c := range pod.Status.ContainerStatuses {
		if c.Name != "dsh" {
			continue
		}
		started = c.Started != nil && *c.Started
		switch c.State.Waiting.Reason {
		case "CrashLoopBackOff", "CreateContainerConfigError", "ImagePullBackOff", "ErrImagePull":
			return DSHStartupFailed
		}
		if c.State.Terminated.Reason != "" {
			return DSHStartupFailed
		}
	}
	return k.warningStage(ctx, pod.Metadata.UID, func(reason, message string) PreparationFailure {
		switch {
		case reason == "FailedScheduling" && pod.Spec.NodeName == "" &&
			(strings.Contains(message, "Insufficient ") || strings.Contains(message, "Too many pods")):
			return InsufficientCapacity
		case reason == "FailedMount" && pod.Status.Phase == "Pending",
			reason == "Unhealthy" && !started && strings.HasPrefix(message, "Startup probe failed:"):
			return VolumeMountFailed
		case reason == "Unhealthy" && pod.Status.Phase == "Running" &&
			strings.HasPrefix(message, "Readiness probe failed:"):
			return DSHStartupFailed
		}
		return ""
	})
}
