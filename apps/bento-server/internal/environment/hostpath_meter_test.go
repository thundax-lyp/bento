package environment

import (
	"os"
	"runtime"
	"syscall"
	"testing"
	"time"
)

func TestHostMeterRequiresBoundRelease(t *testing.T) {
	now := time.Now().UTC()
	j := hostJob{Name: "job", Operation: "op", Volume: "claim/pv", Handle: "volume", StartedAt: now.Add(-3 * time.Second)}
	b := hostBaseline{Job: j, Device: 1, Inode: 2, Size: 32768, Allocated: 16384, TargetBytes: 8192, State: 1, Blocks: []byte{12}, Captured: now.Add(-2 * time.Second)}
	c := CSIReclamationReceipt{OperationID: "op", PVUID: "pv", Driver: "hostpath.csi.k8s.io", VolumeHandle: "volume", Source: "driver", EventID: "event", CompletedAt: now.Add(-time.Second)}
	r := hostRelease{Job: j, Event: c.EventID, Baseline: b.digest(), Remaining: 8192, At: now}
	if !b.confirms(r, c, now) {
		t.Fatal("valid physical evidence rejected")
	}
	extra := r
	extra.Remaining -= blockBytes
	extra.ExcludedBytes = blockBytes
	if !b.confirms(extra, c, now) {
		t.Fatal("independently excluded blocks changed target credit")
	}
	for name, change := range map[string]func(*hostRelease){
		"negative exclusion":  func(x *hostRelease) { x.Remaining += blockBytes; x.ExcludedBytes = -blockBytes },
		"no release":          func(x *hostRelease) { x.Remaining = b.Allocated },
		"partial":             func(x *hostRelease) { x.Remaining += 4096 },
		"unrelated":           func(x *hostRelease) { x.Remaining -= 4096 },
		"different operation": func(x *hostRelease) { x.Job.Operation = "other" },
		"different volume":    func(x *hostRelease) { x.Job.Volume = "claim/other" },
		"different event":     func(x *hostRelease) { x.Event = "other" },
		"different baseline":  func(x *hostRelease) { x.Baseline = "other" },
		"before deletion":     func(x *hostRelease) { x.At = b.Captured },
		"future":              func(x *hostRelease) { x.At = now.Add(time.Second) },
	} {
		bad := r
		change(&bad)
		if b.confirms(bad, c, now) {
			t.Error(name)
		}
	}
}

func TestHostMeterRejectsUnrelatedHoles(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires Linux SEEK_DATA and SEEK_HOLE")
	}
	f, err := os.CreateTemp(t.TempDir(), "sparse")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = f.Truncate(8 * blockBytes); err != nil {
		t.Fatal(err)
	}
	for _, i := range []int64{1, 3} {
		if _, err = f.WriteAt(make([]byte, blockBytes), i*blockBytes); err != nil {
			t.Fatal(err)
		}
	}
	if err = f.Sync(); err != nil {
		t.Fatal(err)
	}
	im := hostImage{f: f}
	if err = syscall.Fstat(int(f.Fd()), &im.stat); err != nil {
		t.Fatal(err)
	}
	b := hostBaseline{Device: uint64(im.stat.Dev), Inode: im.stat.Ino, Size: im.stat.Size, Allocated: im.stat.Blocks*512 + blockBytes, TargetBytes: blockBytes, State: 1, Blocks: []byte{4}}
	if err = im.check(b, 1, true); err != nil {
		t.Fatal(err)
	}
	b.Allocated += 2 * blockBytes
	if err = im.check(b, 1, true); err != nil {
		t.Fatal("additional discarded blocks", err)
	}
	b.Blocks[0] = 8
	if im.check(b, 1, true) == nil {
		t.Fatal("same net bytes but target still mapped")
	}
	b.Blocks[0] = 4
	b.Inode++
	if im.check(b, 1, true) == nil {
		t.Fatal("different image")
	}
}
