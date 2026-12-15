package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func main() {
	timeouts, err := config.LoadTiming(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	observer := environment.Kubernetes{Timeouts: timeouts,
		Kubeconfig: os.Getenv("BENTO_KUBECONFIG"), Context: os.Getenv("BENTO_KUBE_CONTEXT"),
		Namespace: os.Getenv("BENTO_KUBE_NAMESPACE"),
	}
	namespace := os.Getenv("BENTO_FENCE_EVIDENCE_NAMESPACE")
	if namespace == "" {
		log.Fatal("BENTO_FENCE_EVIDENCE_NAMESPACE is required")
	}
	if len(os.Args) == 2 && os.Args[1] == "--watch" {
		if namespace == observer.Namespace || observer.Namespace == "" {
			log.Fatal("separate evidence namespace required")
		}
		for {
			ctx, cancel := context.WithTimeout(context.Background(), timeouts.Get(config.FenceObserver))
			err := observer.ObserveHostPathStops(ctx, namespace)
			cancel()
			if err != nil {
				log.Print(err)
			}
			time.Sleep(time.Second)
		}
	}
	var stopped environment.StopTarget
	input := json.NewDecoder(io.LimitReader(os.Stdin, 16<<10))
	input.DisallowUnknownFields()
	if err := input.Decode(&stopped); err != nil {
		log.Fatal("invalid stop target")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeouts.Get(config.FenceObserver))
	defer cancel()
	evidence, err := observer.ObserveHostPathFence(ctx, stopped)
	if err != nil {
		log.Fatal(err)
	}
	if err := observer.PublishFenceEvidence(ctx, namespace, evidence); err != nil {
		log.Fatal(err)
	}
	log.Print(environment.FenceReceiptName(evidence.Target))
}
