package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/thundax-lyp/bento/apps/bento-server/internal/environment"
)

func loadFenceProbe(path string) (environment.FenceProbe, error) {
	if path == "" {
		return nil, nil
	}
	if !filepath.IsAbs(path) {
		return nil, errors.New("BENTO_FENCE_PROBE must be an absolute executable path")
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0111 == 0 {
		return nil, errors.New("BENTO_FENCE_PROBE must name an executable file")
	}
	return func(ctx context.Context, target environment.FenceTarget) (environment.FenceEvidence, error) {
		body, err := json.Marshal(target)
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		cmd := exec.CommandContext(ctx, path)
		cmd.Dir = filepath.Dir(path)
		cmd.Env = []string{"PATH=" + os.Getenv("PATH")}
		cmd.Stdin = bytes.NewReader(body)
		cmd.WaitDelay = time.Second
		output, err := cmd.Output()
		if err != nil {
			return environment.FenceEvidence{}, err
		}
		var evidence environment.FenceEvidence
		err = json.Unmarshal(output, &evidence)
		return evidence, err
	}, nil
}
