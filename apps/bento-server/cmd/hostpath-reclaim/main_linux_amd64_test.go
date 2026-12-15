package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestOnlyDedicatedOpenMount(t *testing.T) {
	const line = "100 20 0:42 / /var/lib/csi-hostpath-data rw - fuse.ext4 /tmp/test.ext4 rw"
	const fd = "pos:\t0\nmnt_id:\t100\n"
	if !matches(line, fd) {
		t.Fatal("dedicated mount rejected")
	}
	for _, bad := range []string{
		strings.Replace(line, "100 ", "1100 ", 1),
		strings.Replace(line, " / /", " /sub /", 1),
		strings.Replace(line, "fuse.ext4", "ext4", 1),
		strings.Replace(line, "/tmp/test.ext4", "/tmp/test.ext4.other", 1),
		strings.Replace(line, root, "/", 1),
	} {
		if matches(bad, fd) {
			t.Fatalf("unexpected mount accepted %s", bad)
		}
	}
}

func TestReconcile(t *testing.T) {
	var w watcher
	now := time.Unix(10, 0)
	calls := 0
	trim := func() error {
		calls++
		if calls == 2 {
			return errors.New("busy")
		}
		return nil
	}
	for i, s := range []struct {
		elapsed, mtime int
		calls          int
		fail           bool
	}{
		{0, 0, 1, false}, {1, 0, 1, false}, {2, 1, 2, true}, {7, 1, 3, false}, {8, 1, 3, false}, {307, 1, 4, false},
	} {
		err := w.reconcile(now.Add(time.Duration(s.elapsed)*time.Second), now.Add(time.Duration(s.mtime)*time.Second), trim)
		if (err != nil) != s.fail || calls != s.calls {
			t.Fatalf("step %d got %d calls, %v", i, calls, err)
		}
	}
}
