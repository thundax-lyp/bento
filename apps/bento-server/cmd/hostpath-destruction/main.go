package main

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"os"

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
	namespace := os.Getenv("BENTO_DESTRUCTION_EVIDENCE_NAMESPACE")
	if namespace == "" {
		log.Fatal("BENTO_DESTRUCTION_EVIDENCE_NAMESPACE is required")
	}
	var request environment.DestructionObservation
	input := json.NewDecoder(io.LimitReader(os.Stdin, 16<<10))
	input.DisallowUnknownFields()
	if err := input.Decode(&request); err != nil {
		log.Fatal("invalid destruction observation")
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeouts.Get(config.DestructionExecute))
	defer cancel()
	if err := observer.PublishHostPathDestructionReceipt(ctx, namespace, request); err != nil {
		log.Fatal(err)
	}
	log.Print(environment.DestructionReceiptName(request))
}
