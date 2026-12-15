package environment

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

const sandboxResource = "sandboxes.agents.x-k8s.io"
const kubernetesRequestTimeout = 5 * time.Second

var ErrStorageUnavailable = errors.New("workspace volume unavailable")

const dshWorkspaceHome = "/workspace/.dsh"

// Kubernetes uses Agent Sandbox v1beta1 and a dedicated kubeconfig context.
// The image entrypoint must serve DSH on Port, include sh and awk, and
// publish the current native token only to /run/bento/launch-token.
type Kubernetes struct {
	WatchHostPathFence                  bool
	Timeouts                            config.Timing
	Kubeconfig, Context, Namespace      string
	Template, Image, RuntimeClass       string
	StorageClass, Capacity, AppDomain   string
	AccessMode                          string
	Port                                int
	ProbeFence                          FenceProbe
	PDFMaxBytes, PDFWorkspaceQuotaBytes int64
}

type object = map[string]any

type fields struct {
	Metadata struct {
		Name, UID         string
		ResourceVersion   string
		Annotations       map[string]string
		Finalizers        []string
		Generation        int64
		DeletionTimestamp *string
		Labels            map[string]string
		OwnerReferences   []struct {
			UID        string
			Controller bool
		}
	}
	Spec struct {
		VolumeName, NodeName, OperatingMode string
		PersistentVolumeReclaimPolicy       string
		CSI                                 struct {
			Driver, VolumeHandle string
			VolumeAttributes     struct {
				ClusterID, Pool, RadosNamespace, ImageName, StaticVolume string
			}
		}
		ClaimRef struct{ Name, Namespace, UID string }
		Volumes  []struct {
			Name                  string
			PersistentVolumeClaim struct {
				ClaimName string
				ReadOnly  bool
			}
		}
		Containers []struct {
			Name, Image  string
			VolumeMounts []struct {
				Name, MountPath, SubPath, SubPathExpr string
				ReadOnly                              bool
			}
		}
	}
	Status struct {
		Phase, PodIP      string
		NodeInfo          struct{ BootID string }
		ContainerStatuses []struct {
			Name    string
			Started *bool
			State   struct {
				Waiting, Terminated struct{ Reason string }
			}
		}
		Conditions []struct {
			Type, Status, Reason string
			ObservedGeneration   int64
		}
	}
}

func (k Kubernetes) command(ctx context.Context, args ...string) (*exec.Cmd, error) {
	if k.Kubeconfig == "" || k.Context == "" || k.Namespace == "" {
		return nil, errors.New("sandbox kubeconfig, context and namespace must be explicit")
	}
	flags := []string{"--kubeconfig", k.Kubeconfig, "--context", k.Context, "--namespace", k.Namespace, "--request-timeout=" + kubernetesRequestTimeout.String()}
	return exec.CommandContext(ctx, "kubectl", append(flags, args...)...), nil
}

func (k Kubernetes) run(ctx context.Context, input []byte, args ...string) ([]byte, error) {
	cmd, err := k.command(ctx, args...)
	if err != nil {
		return nil, err
	}
	cmd.Stdin = bytes.NewReader(input)
	return cmd.Output()
}

func (k Kubernetes) get(ctx context.Context, resource, name string) (fields, error) {
	var f fields
	data, err := k.run(ctx, nil, "get", resource, name, "-o", "json")
	if err != nil {
		return f, err
	}
	err = json.Unmarshal(data, &f)
	return f, err
}

// lookup returns absent only when the Kubernetes API confirms NotFound.
func (k Kubernetes) lookup(ctx context.Context, resource, name string) (fields, bool, error) {
	var f fields
	data, err := k.run(ctx, nil, "get", resource, name, "--ignore-not-found", "-o", "json")
	if err != nil || len(data) == 0 {
		return f, false, err
	}
	err = json.Unmarshal(data, &f)
	return f, true, err
}

func (k Kubernetes) create(ctx context.Context, api, kind, name string, labels map[string]string, spec object) error {
	data, err := json.Marshal(object{"apiVersion": api, "kind": kind, "spec": spec,
		"metadata": object{"name": name, "namespace": k.Namespace, "labels": labels}})
	if err != nil {
		return err
	}
	_, err = k.run(ctx, data, "create", "-f", "-")
	return createFailure(err)
}

func names(a Allocation) (claim, sandbox, owner string) {
	workspace := sha256.Sum256([]byte(a.WorkspaceID))
	key := sha256.Sum256([]byte(a.Key))
	identity := sha256.Sum256([]byte(a.MemberID + "\x00" + a.WorkspaceID + "\x00" + a.Key + "\x00" + a.Template))
	return fmt.Sprintf("workspace-%x", workspace[:16]), fmt.Sprintf("dsh-%x", key[:16]), fmt.Sprintf("%x", identity[:28])
}

func (k Kubernetes) volume(ctx context.Context, claimName, owner string) (string, string, error) {
	claimUID, pv, err := k.boundVolume(ctx, claimName, owner)
	return claimUID, pv.Metadata.UID, err
}

func (k Kubernetes) boundVolume(ctx context.Context, claimName, owner string) (string, fields, error) {
	claim, err := k.get(ctx, "pvc", claimName)
	if err != nil {
		return "", fields{}, volumeReadError(err)
	}
	if claim.Metadata.Labels["bento-owner"] == owner && claim.Metadata.UID != "" &&
		claim.Metadata.DeletionTimestamp == nil && claim.Status.Phase == "Pending" {
		return "", fields{}, pendingClaim{uid: claim.Metadata.UID}
	}
	if claim.Metadata.Labels["bento-owner"] != owner {
		return "", fields{}, ErrBindingMismatch
	}
	if claim.Metadata.UID == "" ||
		claim.Metadata.DeletionTimestamp != nil || claim.Status.Phase != "Bound" || claim.Spec.VolumeName == "" {
		return "", fields{}, ErrStorageUnavailable
	}
	pv, err := k.get(ctx, "pv", claim.Spec.VolumeName)
	if err != nil {
		return "", fields{}, volumeReadError(err)
	}
	ref := pv.Spec.ClaimRef
	if pv.Metadata.UID == "" || pv.Metadata.DeletionTimestamp != nil || pv.Status.Phase != "Bound" {
		return "", fields{}, ErrStorageUnavailable
	}
	if ref.UID != claim.Metadata.UID || ref.Name != claimName || ref.Namespace != k.Namespace {
		return "", fields{}, ErrBindingMismatch
	}
	return claim.Metadata.UID, pv, nil
}

// An API transport or authentication failure says nothing about the volume.
func volumeReadError(err error) error {
	var exit *exec.ExitError
	if errors.As(err, &exit) && strings.HasPrefix(string(exit.Stderr), "Error from server (NotFound):") {
		return ErrStorageUnavailable
	}
	return err
}

func (k Kubernetes) Ensure(ctx context.Context, a Allocation) error {
	if a.Template == "" || a.Template != k.Template || k.Image == "" || k.StorageClass == "" ||
		k.Capacity == "" || k.Port < 1 || k.Port > 65535 || k.AppDomain == "" {
		return errors.New("invalid sandbox template configuration")
	}
	claim, sandbox, owner := names(a)
	labels := map[string]string{"bento-owner": owner}
	mode := k.AccessMode
	if mode == "" {
		mode = "ReadWriteOncePod"
	}
	if mode != "ReadWriteOncePod" && mode != "ReadWriteOnce" {
		return errors.New("workspace requires a single writer access mode")
	}
	_, claimExists, err := k.lookup(ctx, "pvc", claim)
	if err != nil {
		return err
	}
	existing, sandboxExists, err := k.lookup(ctx, sandboxResource, sandbox)
	if err != nil {
		return err
	}
	if !claimExists {
		if sandboxExists {
			return errors.New("existing Sandbox has no original PVC")
		}
		if err := k.create(ctx, "v1", "PersistentVolumeClaim", claim, labels, object{
			"storageClassName": k.StorageClass, "accessModes": []string{mode},
			"resources": object{"requests": object{"storage": k.Capacity}},
		}); err != nil {
			return err
		}
	}
	claimUID, volumeUID, err := k.volume(ctx, claim, owner)
	if err != nil {
		return err
	}

	if sandboxExists {
		if !matches(existing, owner, claimUID, volumeUID) {
			return errors.New("existing Sandbox does not match the allocation")
		}
		return nil
	}
	labels["bento-pvc"] = claimUID
	labels["bento-pv"] = volumeUID
	mount := object{"name": "workspace", "mountPath": "/workspace"}
	mountCheck := "awk '$5 == \"/workspace\" { found=1 } END { exit !found }' /proc/self/mountinfo"
	env := []object{
		{"name": "DSH_HOME", "value": dshWorkspaceHome},
		{"name": "BENTO_DSH_HOST", "valueFrom": object{"fieldRef": object{"fieldPath": "status.podIP"}}},
		{"name": "BENTO_DSH_PORT", "value": strconv.Itoa(k.Port)},
		{"name": "BENTO_DSH_AUTHORITY", "value": a.WorkspaceID + "." + k.AppDomain},
	}
	if k.PDFMaxBytes > 0 && k.PDFWorkspaceQuotaBytes > 0 {
		env = append(env,
			object{"name": "BENTO_PDF_MAX_BYTES", "value": strconv.FormatInt(k.PDFMaxBytes, 10)},
			object{"name": "BENTO_PDF_WORKSPACE_QUOTA_BYTES", "value": strconv.FormatInt(k.PDFWorkspaceQuotaBytes, 10)},
		)
	}
	pod := object{
		"automountServiceAccountToken": false,
		"containers": []object{{
			"name": "dsh", "image": k.Image, "volumeMounts": []object{mount},
			"env":            env,
			"startupProbe":   object{"exec": object{"command": []string{"sh", "-c", mountCheck}}, "failureThreshold": 10},
			"readinessProbe": object{"tcpSocket": object{"port": k.Port}},
		}},
		"volumes": []object{{"name": "workspace", "persistentVolumeClaim": object{"claimName": claim}}},
	}
	if k.RuntimeClass != "" {
		pod["runtimeClassName"] = k.RuntimeClass
	}
	spec := object{"podTemplate": object{"spec": pod}}
	return k.create(ctx, "agents.x-k8s.io/v1beta1", "Sandbox", sandbox, labels, spec)
}

func matches(f fields, owner, claimUID, volumeUID string) bool {
	labels := f.Metadata.Labels
	return f.Metadata.UID != "" && f.Metadata.DeletionTimestamp == nil &&
		labels["bento-owner"] == owner && labels["bento-pvc"] == claimUID && labels["bento-pv"] == volumeUID
}

func (f fields) ready(generation int64) bool {
	for _, c := range f.Status.Conditions {
		if c.Type == "Ready" && c.Status == "True" && (generation == 0 || c.ObservedGeneration == generation) {
			return true
		}
	}
	return false
}

func (f fields) mounted(claim, image string) bool {
	for _, v := range f.Spec.Volumes {
		if v.Name != "workspace" || v.PersistentVolumeClaim.ClaimName != claim || v.PersistentVolumeClaim.ReadOnly {
			continue
		}
		for _, c := range f.Spec.Containers {
			if c.Name != "dsh" || c.Image != image {
				continue
			}
			for _, m := range c.VolumeMounts {
				if m.Name == v.Name && m.MountPath == "/workspace" && !m.ReadOnly && m.SubPath == "" && m.SubPathExpr == "" {
					return true
				}
			}
		}
	}
	return false
}

// InspectStopBinding identifies a potential writer even when DSH cannot serve requests.
func (k Kubernetes) InspectStopBinding(ctx context.Context, a Allocation) (Observation, error) {
	observation, sandbox, pod, err := k.inspectWriter(ctx, a)
	if err != nil {
		return Observation{}, err
	}
	if sandbox.Spec.OperatingMode != "Running" || pod.Spec.NodeName == "" {
		return Observation{}, errors.New("scheduled writer not confirmed")
	}
	return observation, nil
}

func (k Kubernetes) inspectWriter(ctx context.Context, a Allocation) (Observation, fields, fields, error) {
	var empty Observation
	if a.Template == "" || a.Template != k.Template {
		return empty, fields{}, fields{}, errors.New("sandbox template version does not match")
	}
	claim, name, owner := names(a)
	claimUID, volumeUID, err := k.volume(ctx, claim, owner)
	if err != nil {
		return empty, fields{}, fields{}, err
	}
	sandbox, err := k.get(ctx, sandboxResource, name)
	if err != nil {
		return empty, fields{}, fields{}, err
	}
	if sandbox.Metadata.DeletionTimestamp == nil && !matches(sandbox, owner, claimUID, volumeUID) {
		return empty, fields{}, fields{}, ErrBindingMismatch
	}
	if sandbox.Metadata.DeletionTimestamp != nil || sandbox.Spec.OperatingMode == "Suspended" {
		return empty, fields{}, fields{}, errors.New("sandbox binding not confirmed")
	}
	pod, err := k.get(ctx, "pod", name)
	if err != nil || pod.Metadata.UID == "" || pod.Metadata.DeletionTimestamp != nil {
		return empty, fields{}, fields{}, errors.New("sandbox Pod mount not confirmed")
	}
	if !pod.mounted(claim, k.Image) {
		return empty, fields{}, fields{}, ErrBindingMismatch
	}
	for _, ref := range pod.Metadata.OwnerReferences {
		if ref.Controller && ref.UID == sandbox.Metadata.UID {
			volume := claimUID + "/" + volumeUID
			return Observation{
				Allocation: a, Volume: volume, MountedVolume: volume,
				Binding: Binding{Instance: pod.Metadata.UID, Version: sandbox.bindingVersion()},
			}, sandbox, pod, nil
		}
	}
	return empty, fields{}, fields{}, ErrBindingMismatch
}

func (k Kubernetes) Inspect(ctx context.Context, a Allocation) (Observation, error) {
	observation, sandbox, pod, err := k.inspectWriter(ctx, a)
	if err != nil {
		var pending pendingClaim
		if errors.As(err, &pending) {
			if stage := k.pendingVolume(ctx, pending.uid); stage != "" {
				return Observation{}, stage
			}
		}
		return Observation{}, err
	}
	if !sandbox.ready(sandbox.Metadata.Generation) || pod.Status.Phase != "Running" ||
		!pod.ready(0) || net.ParseIP(pod.Status.PodIP) == nil {
		if !pod.ready(0) {
			if stage := k.podPreparation(ctx, pod); stage != "" {
				return observation, stage
			}
		}
		// Report that the expected writer is visible while readiness is pending.
		return observation, errors.New("sandbox readiness not confirmed")
	}
	_, name, _ := names(a)
	// A streaming exec can wait on an unreachable kubelet beyond the API
	// request timeout. Bound the local process so the portal can recover.
	probe, cancel := context.WithTimeout(ctx, kubernetesRequestTimeout)
	token, err := k.run(probe, nil, "exec", name, "-c", "dsh", "--", "cat", "/run/bento/launch-token")
	cancel()
	launchToken := strings.TrimSpace(string(token))
	current, readErr := k.get(ctx, "pod", name)
	if readErr == nil && current.Metadata.UID != pod.Metadata.UID {
		return Observation{}, ErrBindingMismatch
	}
	if err != nil || readErr != nil ||
		current.Metadata.DeletionTimestamp != nil || current.Status.PodIP != pod.Status.PodIP || !current.ready(0) {
		return observation, errors.New("DSH launch token is unavailable")
	}
	if launchToken == "" {
		return observation, DSHStartupFailed
	}
	observation.DSHReady = true
	observation.Target = "http://" + net.JoinHostPort(pod.Status.PodIP, strconv.Itoa(k.Port))
	observation.AppURL = "https://" + a.WorkspaceID + "." + k.AppDomain
	observation.LaunchToken = launchToken
	return observation, nil
}

// ConfirmRoute verifies a live writable mount and re-reads the entire writer
// after the probe. The caller compares the result with its original observation.
func (k Kubernetes) ConfirmRoute(ctx context.Context, a Allocation) (Observation, error) {
	_, name, _ := names(a)
	probe, cancel := context.WithTimeout(ctx, kubernetesRequestTimeout)
	defer cancel()
	data, err := k.run(probe, nil, "exec", name, "-c", "dsh", "--", "cat", "/proc/self/mountinfo")
	if err != nil {
		return Observation{}, err
	}
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) > 6 && f[4] == "/workspace" && strings.Contains(","+f[5]+",", ",rw,") {
			return k.Inspect(ctx, a)
		}
	}
	return Observation{}, ErrBindingMismatch
}
