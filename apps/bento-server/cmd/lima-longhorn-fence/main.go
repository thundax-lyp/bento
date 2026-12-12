package main

import (
	"context"
	"flag"
	"log"
	"os"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/config"
	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func main() {
	sandbox := flag.String("sandbox", "", "original Bento Sandbox name")
	operation := flag.String("operation", "", "accepted Bento stop or release operation ID")
	control := flag.String("control", "", "dedicated Lima control guest")
	writer := flag.String("writer", "", "original Kubernetes node and matching Lima guest")
	powerOffHeld := flag.Bool("power-off-held", false, "operator holds original writer VM powered off through handover")
	flag.Parse()
	receipts := os.Getenv("BENTO_FENCE_EVIDENCE_NAMESPACE")
	if *sandbox == "" || *operation == "" || *control == "" || *writer == "" || *control == *writer || receipts == "" || os.Getenv("LIMA_HOME") == "" {
		log.Fatal("sandbox, operation, dedicated Lima home, distinct control and writer guests, and receipt namespace are required")
	}
	timing, err := config.LoadTiming(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	observer := environment.Kubernetes{Timeouts: timing,
		Kubeconfig: os.Getenv("BENTO_KUBECONFIG"), Context: os.Getenv("BENTO_KUBE_CONTEXT"),
		Namespace: os.Getenv("BENTO_KUBE_NAMESPACE"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), timing.Get(config.FenceObserver))
	defer cancel()
	evidence, err := observer.ObserveLimaLonghornFence(ctx, *sandbox, *operation, *control, *writer, *powerOffHeld)
	if err != nil {
		log.Fatal(err)
	}
	if err := observer.PublishFenceEvidence(ctx, receipts, evidence); err != nil {
		log.Fatal(err)
	}
	log.Printf("published %s (%s) for stop %s", environment.FenceReceiptName(evidence.Target), evidence.Source, evidence.Target.OperationID)
}
