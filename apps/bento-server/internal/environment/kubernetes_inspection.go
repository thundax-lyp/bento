package environment

import (
	"context"
	"errors"
	"strings"
	"sync"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
)

// ShareConcurrentInspections lets requests inspecting the same allocation
// concurrently share one live Kubernetes probe. Completed probes are never
// cached. Each caller still checks its own grant and persisted Workspace.
func (k *Kubernetes) ShareConcurrentInspections() {
	k.reader = new(pointReader)
	k.inspections = &inspectionGroup{
		inflight: make(map[Allocation]*inspection),
		tokens:   make(map[Allocation]launchCredential),
	}
}

type inspectionGroup struct {
	mu       sync.Mutex
	inflight map[Allocation]*inspection
	tokens   map[Allocation]launchCredential
}

type inspection struct {
	done   chan struct{}
	result Observation
	err    error
}

func (k Kubernetes) Inspect(ctx context.Context, allocation Allocation) (Observation, error) {
	if k.inspections == nil {
		return k.inspect(ctx, allocation)
	}
	if err := ctx.Err(); err != nil {
		return Observation{}, err
	}
	group := k.inspections
	group.mu.Lock()
	current := group.inflight[allocation]
	if current == nil {
		current = &inspection{done: make(chan struct{})}
		group.inflight[allocation] = current
		// One waiting request can leave without cancelling the others.
		probe, cancel := context.WithTimeout(context.WithoutCancel(ctx), k.Timeouts.Get(config.GatewayBinding))
		go func() {
			defer cancel()
			current.result, current.err = k.inspect(probe, allocation)
			group.mu.Lock()
			delete(group.inflight, allocation)
			close(current.done)
			group.mu.Unlock()
		}()
	}
	group.mu.Unlock()

	select {
	case <-ctx.Done():
		return Observation{}, ctx.Err()
	case <-current.done:
		return current.result, current.err
	}
}

type containerGeneration struct{ podUID, containerID string }

func generation(pod fields) containerGeneration {
	for _, runtime := range pod.Status.ContainerStatuses {
		if runtime.Name == "dsh" {
			return containerGeneration{pod.Metadata.UID, runtime.ContainerID}
		}
	}
	return containerGeneration{}
}

type launchCredential struct {
	generation containerGeneration
	token      string
}

func (g *inspectionGroup) findToken(a Allocation, current containerGeneration) string {
	if g == nil || current.containerID == "" {
		return ""
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	cached := g.tokens[a]
	if cached.generation != current {
		return ""
	}
	return cached.token
}

func (g *inspectionGroup) rememberToken(a Allocation, current containerGeneration, token string) {
	if g == nil || current.containerID == "" {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if _, exists := g.tokens[a]; !exists && len(g.tokens) >= 256 {
		clear(g.tokens)
	}
	g.tokens[a] = launchCredential{current, token}
}

func (k Kubernetes) launchToken(ctx context.Context, a Allocation, pod fields) (string, error) {
	// The live binding probe still verifies PVC, PV, Sandbox and Pod for each
	// inspection. Only the immutable credential from that container is reused.
	runtime := generation(pod)
	if token := k.inspections.findToken(a, runtime); token != "" {
		return token, nil
	}
	_, name, _ := names(a)
	// Bound the streaming exec independently of the API request timeout.
	probe, cancel := context.WithTimeout(ctx, kubernetesRequestTimeout)
	data, err := k.run(probe, nil, "exec", name, "-c", "dsh", "--", "cat", "/run/bento/launch-token")
	cancel()
	current, readErr := k.get(ctx, "pod", name)
	if readErr == nil && current.Metadata.UID != pod.Metadata.UID {
		return "", ErrBindingMismatch
	}
	if err != nil || readErr != nil || current.Metadata.DeletionTimestamp != nil ||
		current.Status.PodIP != pod.Status.PodIP || !current.ready(0) || generation(current) != runtime {
		return "", errors.New("DSH launch token is unavailable")
	}
	token := strings.TrimSpace(string(data))
	if token == "" {
		return "", DSHStartupFailed
	}
	k.inspections.rememberToken(a, runtime, token)
	return token, nil
}
