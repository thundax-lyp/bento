package environment

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/url"
	"strings"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

const (
	retrievalLabel          = "bento-retrieval"
	retrievalOperationLabel = "bento-retrieval-operation"
)

var ErrRetainedVolumeUnverified = errors.New("original retained volume or release is unverified")

// RetrievalTarget is loaded from the caller's durable, authorized retrieval
// operation while the retained Workspace is locked against reopening or destruction.
type RetrievalTarget struct {
	Released                  StopTarget
	OperationID, RelativePath string
	RetainUntil               time.Time
}

type RetrievalResult struct {
	JobUID  string
	Cleanup string
}

// KubernetesRetrier uses separate runner credentials for the temporary Job.
type KubernetesRetrier struct {
	Provider, Runner Kubernetes
	Image            string
}

// VerifyRunnerIdentity catches deployment with the Provider or user credentials.
func (r KubernetesRetrier) VerifyRunnerIdentity(ctx context.Context) error {
	data, err := r.Runner.run(ctx, nil, "auth", "whoami", "-o", "json")
	var identity struct {
		Status struct{ UserInfo struct{ Username string } }
	}
	if err != nil || json.Unmarshal(data, &identity) != nil ||
		identity.Status.UserInfo.Username != "system:serviceaccount:"+r.Runner.Namespace+":bento-retrieval" {
		return errors.New("retrieval requires the bento-retrieval service account")
	}
	return nil
}

func (r RetrievalTarget) valid(now time.Time) bool {
	return r.OperationID != "" && r.Released.OperationID != "" && r.RelativePath != "." &&
		fs.ValidPath(r.RelativePath) && now.Before(r.RetainUntil)
}

// Retrieve copies one file into a private staging writer. The caller publishes
// only after successful completion, confirmed cleanup and renewed authorization.
func (r KubernetesRetrier) Retrieve(ctx context.Context, target RetrievalTarget, staging io.Writer) (result RetrievalResult, err error) {
	result.Cleanup = "not_started"
	if !target.valid(time.Now()) || staging == nil || r.Image == "" || r.Runner.Namespace != r.Provider.Namespace {
		return result, errors.New("retrieval target or authorization is invalid or expired")
	}
	target.RetainUntil = target.RetainUntil.UTC()
	ctx, cancel := context.WithDeadline(ctx, target.RetainUntil)
	defer cancel()
	ctx, timeout := context.WithTimeout(ctx, r.Runner.Timeouts.Get(config.RetrievalExecute))
	defer timeout()
	claim, err := r.verifyRetrieval(ctx, target)
	if err != nil {
		return result, err
	}

	raw, err := json.Marshal(target)
	if err != nil {
		return result, err
	}
	name := retrievalJobName(target.OperationID)
	digest := bindingDigest(raw)[:48]
	labels := map[string]string{retrievalLabel: digest, retrievalOperationLabel: name}
	result.Cleanup = string(StopPending)
	deadline, _ := ctx.Deadline()
	seconds := int(time.Until(deadline).Seconds()) + 1
	if seconds < 1 || ctx.Err() != nil {
		result.Cleanup = "not_started"
		return result, errors.New("retrieval window expired before job creation")
	}
	spec := retrievalJob(claim, r.Image, labels, seconds, int(r.Runner.Timeouts.Get(config.RetrievalJobTTL).Seconds()))
	createErr := r.Runner.create(ctx, "batch/v1", "Job", name, labels, spec)
	// Reconcile a lost create response with the exact operation's job.
	reconcile, cancelReconcile := context.WithTimeout(context.WithoutCancel(ctx), r.Runner.Timeouts.Get(config.RetrievalReconcile))
	job, lookupErr := r.Runner.get(reconcile, "job", name)
	cancelReconcile()
	if lookupErr != nil {
		return result, errors.Join(createErr, lookupErr)
	}
	if job.Metadata.UID == "" || job.Metadata.Labels[retrievalLabel] != digest ||
		job.Metadata.Labels[retrievalOperationLabel] != name {
		return result, errors.New("retrieval job belongs to another request")
	}
	result.JobUID = job.Metadata.UID
	defer func() {
		if cleanupErr := r.Runner.cleanRetrieval(ctx, name, job.Metadata.UID); cleanupErr != nil {
			err = errors.Join(err, cleanupErr)
			return
		}
		result.Cleanup = "confirmed"
	}()
	if job.Metadata.DeletionTimestamp != nil {
		return result, errors.New("retrieval job is already terminating")
	}
	pod, err := r.waitReader(ctx, claim, job.Metadata.UID, digest)
	if err != nil {
		return result, err
	}
	if _, err := r.verifyRetrieval(ctx, target); err != nil {
		return result, err
	}
	const extract = `set -eu
awk '$5=="/workspace" && $6 ~ /(^|,)ro(,|$)/ { found=1 } END { exit !found }' /proc/self/mountinfo
file="/workspace/$1"
[ "$(realpath -e -- "$file")" = "$file" ]
[ -f "$file" ]
( set -C; : > /tmp/bento-retrieval-consumed )
exec cat -- "$file"`
	cmd, err := r.Runner.command(ctx, "exec", pod.Metadata.Name, "-c", "reader", "--", "sh", "-c", extract, "read", target.RelativePath)
	if err != nil {
		return result, err
	}
	cmd.Stdout = staging
	if err := cmd.Run(); err != nil {
		return result, errors.New("could not read the authorized regular file from the read-only mount")
	}
	_, err = r.verifyRetrieval(ctx, target)
	return result, err
}

func retrievalJobName(operationID string) string {
	return "retrieve-" + bindingDigest([]byte(operationID))[:32]
}

// CleanRetrieval reconciles an interrupted Job before another attempt may
// mount the original volume, even when the original retention window expired.
func (r KubernetesRetrier) CleanRetrieval(ctx context.Context, target RetrievalTarget) (string, error) {
	name := retrievalJobName(target.OperationID)
	data, err := r.Runner.run(ctx, nil, "get", "job", name, "--ignore-not-found", "-o", "json")
	if err != nil {
		return "", err
	}
	if len(data) != 0 {
		var job fields
		if json.Unmarshal(data, &job) != nil || job.Metadata.UID == "" ||
			job.Metadata.Labels[retrievalOperationLabel] != name {
			return "", errors.New("retrieval cleanup could not verify job ownership")
		}
		return job.Metadata.UID, r.Runner.cleanRetrieval(ctx, name, job.Metadata.UID)
	}
	data, err = r.Runner.run(ctx, nil, "get", "pods", "-l", retrievalOperationLabel+"="+name, "-o", "json")
	var pods struct{ Items []fields }
	if err != nil || json.Unmarshal(data, &pods) != nil || len(pods.Items) != 0 {
		return "", errors.New("retrieval cleanup could not confirm absence of reader pods")
	}
	return "", nil
}

func retrievalJob(claim, image string, labels map[string]string, seconds, ttl int) object {
	return object{
		"backoffLimit": 0, "activeDeadlineSeconds": seconds, "ttlSecondsAfterFinished": ttl,
		"template": object{"metadata": object{"labels": labels}, "spec": object{
			"automountServiceAccountToken": false, "restartPolicy": "Never", "terminationGracePeriodSeconds": 5,
			"securityContext": object{"seccompProfile": object{"type": "RuntimeDefault"}},
			"containers": []object{{
				"name": "reader", "image": image, "command": []string{"sleep", "120"},
				"securityContext": object{"allowPrivilegeEscalation": false, "capabilities": object{"drop": []string{"ALL"}}},
				"volumeMounts":    []object{{"name": "workspace", "mountPath": "/workspace", "readOnly": true}},
			}},
			"volumes": []object{{"name": "workspace", "persistentVolumeClaim": object{"claimName": claim, "readOnly": true}}},
		}},
	}
}

func (r KubernetesRetrier) verifyRetrieval(ctx context.Context, target RetrievalTarget) (string, error) {
	if !target.valid(time.Now()) {
		return "", errors.New("retention period expired")
	}
	claim, pvName, err := r.Provider.retainedVolume(ctx, target.Released)
	if err != nil {
		return "", err
	}
	claimUID, _, _ := strings.Cut(target.Released.Volume, "/")
	runnerClaim, err := r.Runner.get(ctx, "pvc", claim)
	if err != nil || runnerClaim.Metadata.UID != claimUID || runnerClaim.Spec.VolumeName != pvName ||
		runnerClaim.Metadata.DeletionTimestamp != nil || runnerClaim.Status.Phase != "Bound" {
		return "", errors.New("retrieval runner cannot verify the original PVC")
	}
	return claim, nil
}

// VerifyRetainedVolume checks the original volume, release receipt and destruction pin without mounting it.
func (k Kubernetes) VerifyRetainedVolume(ctx context.Context, stopped StopTarget) error {
	_, _, err := k.retainedVolume(ctx, stopped)
	return err
}

func (k Kubernetes) retainedVolume(ctx context.Context, stopped StopTarget) (string, string, error) {
	claim, name, owner := names(stopped.Allocation)
	claimUID, pv, err := k.boundVolume(ctx, claim, owner)
	if err != nil || claimUID+"/"+pv.Metadata.UID != stopped.Volume {
		return "", "", ErrRetainedVolumeUnverified
	}
	sandbox, err := k.get(ctx, sandboxResource, name)
	if err != nil || !matches(sandbox, owner, claimUID, pv.Metadata.UID) ||
		sandbox.bindingVersion() != stopped.BindingVersion || !sandbox.suspended() {
		return "", "", ErrRetainedVolumeUnverified
	}
	if _, destroying := sandbox.Metadata.Annotations[destructionAnnotation]; destroying {
		return "", "", ErrRetainedVolumeUnverified
	}
	raw := sandbox.Metadata.Annotations[stopAnnotation]
	var checkpoint stopCheckpoint
	if json.Unmarshal([]byte(raw), &checkpoint) != nil || checkpoint.Operation != stopped.OperationID ||
		checkpoint.Instance != stopped.Instance || checkpoint.Driver != pv.Spec.CSI.Driver ||
		checkpoint.VolumeHandle != pv.Spec.CSI.VolumeHandle ||
		sandbox.Metadata.Annotations[releasedAnnotation] != bindingDigest([]byte(raw)) {
		return "", "", ErrRetainedVolumeUnverified
	}
	return claim, pv.Metadata.Name, nil
}

func (k Kubernetes) retrievalPods(ctx context.Context, uid string) ([]fields, error) {
	data, err := k.run(ctx, nil, "get", "pods", "-l", "batch.kubernetes.io/controller-uid="+uid, "-o", "json")
	if err != nil {
		return nil, err
	}
	var pods struct{ Items []fields }
	err = json.Unmarshal(data, &pods)
	return pods.Items, err
}

func (r KubernetesRetrier) waitReader(ctx context.Context, claim, uid, digest string) (fields, error) {
	ticker := time.NewTicker(r.Runner.Timeouts.Get(config.RetrievalPoll))
	defer ticker.Stop()
	for {
		pods, err := r.Runner.retrievalPods(ctx, uid)
		if err != nil {
			return fields{}, err
		}
		if len(pods) > 1 {
			return fields{}, errors.New("retrieval job has multiple pods")
		}
		if len(pods) == 1 && (pods[0].Status.Phase == "Failed" || pods[0].Status.Phase == "Succeeded") {
			return fields{}, errors.New("retrieval reader exited before the file was copied")
		}
		if len(pods) == 1 && pods[0].ready(0) {
			pod := pods[0]
			for _, owner := range pod.Metadata.OwnerReferences {
				if owner.Controller && owner.UID == uid && pod.Metadata.Labels[retrievalLabel] == digest &&
					pod.Metadata.DeletionTimestamp == nil && readerMount(pod, claim, r.Image) {
					return pod, nil
				}
			}
			return fields{}, errors.New("retrieval pod does not use the original read-only mount")
		}
		select {
		case <-ctx.Done():
			return fields{}, ctx.Err()
		case <-ticker.C:
		}
	}
}

func readerMount(pod fields, claim, image string) bool {
	if len(pod.Spec.Volumes) != 1 || len(pod.Spec.Containers) != 1 {
		return false
	}
	volume, reader := pod.Spec.Volumes[0], pod.Spec.Containers[0]
	if reader.Name != "reader" || reader.Image != image || len(reader.VolumeMounts) != 1 {
		return false
	}
	mount := reader.VolumeMounts[0]
	return volume.PersistentVolumeClaim.ClaimName == claim && volume.PersistentVolumeClaim.ReadOnly &&
		mount.Name == volume.Name && mount.MountPath == "/workspace" && mount.ReadOnly &&
		mount.SubPath == "" && mount.SubPathExpr == ""
}

func (k Kubernetes) cleanRetrieval(ctx context.Context, name, uid string) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), k.Timeouts.Get(config.RetrievalCleanup))
	defer cancel()
	path := "/apis/batch/v1/namespaces/" + url.PathEscape(k.Namespace) + "/jobs/" + name
	options, _ := json.Marshal(object{"preconditions": object{"uid": uid}, "propagationPolicy": "Foreground"})
	_, _ = k.run(ctx, options, "delete", "--raw", path, "-f", "-")
	ticker := time.NewTicker(k.Timeouts.Get(config.RetrievalPoll))
	defer ticker.Stop()
	for {
		job, err := k.run(ctx, nil, "get", "job", name, "--ignore-not-found", "-o", "name")
		pods, podErr := k.retrievalPods(ctx, uid)
		if err == nil && len(job) == 0 && podErr == nil && len(pods) == 0 {
			return nil
		}
		select {
		case <-ctx.Done():
			return errors.New("retrieval job cleanup could not be confirmed")
		case <-ticker.C:
		}
	}
}
