package environment

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var uuidPattern = regexp.MustCompile("^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$")
var pvPattern = regexp.MustCompile("^pvc-[0-9a-f-]{36}$")
var jobPattern = regexp.MustCompile("^destroy-[0-9a-f]{48}$")
var blockSize = regexp.MustCompile(`(?m)^Block size:\s+4096$`)
var blockCount = regexp.MustCompile(`Blockcount:\s+(\d+)`)
var errUnverified = errors.New("physical allocation unverified")

// The storage observer reads a dedicated, locally mounted sparse image. Never
// pass a workspace filename to debugfs. Only validated inode numbers are used.
type hostImage struct {
	ctx  context.Context
	f    *os.File
	stat syscall.Stat_t
}

func (im hostImage) debug(query string) (string, error) {
	cmd := exec.CommandContext(im.ctx, "debugfs", "-R", query, "/proc/self/fd/3")
	cmd.ExtraFiles = []*os.File{im.f}
	cmd.Env = append(os.Environ(), "LC_ALL=C")
	data, err := cmd.Output()
	return strings.TrimSpace(string(data)), err
}

type inodeEntry struct {
	num string
	dir bool
}

func (im hostImage) list(ino string) (map[string]inodeEntry, error) {
	raw, err := im.debug("ls -p <" + ino + ">")
	if err != nil {
		return nil, err
	}
	entries := map[string]inodeEntry{}
	dot := false
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Split(line, "/")
		if len(fields) != 8 || len(fields[2]) != 6 {
			return nil, errUnverified
		}
		id, err := strconv.ParseUint(fields[1], 10, 32)
		if err != nil {
			return nil, err
		}
		if id == 0 {
			continue
		}
		switch fields[5] {
		case ".":
			dot = fields[1] == ino
		case "..":
		default:
			entries[fields[5]] = inodeEntry{fields[1], strings.HasPrefix(fields[2], "04")}
		}
	}
	if !dot {
		return nil, errUnverified
	}
	return entries, nil
}

func (im hostImage) blocks(ino string) ([]int64, error) {
	meta, err := im.debug("stat <" + ino + ">")
	m := blockCount.FindStringSubmatch(meta)
	if err != nil || m == nil {
		return nil, errUnverified
	}
	sectors, err := strconv.ParseInt(m[1], 10, 64)
	if err != nil || sectors == 0 {
		return nil, err
	}
	raw, err := im.debug("blocks <" + ino + ">")
	ids := strings.Fields(raw)
	if err != nil || int64(len(ids))*8 != sectors {
		return nil, errUnverified
	}
	out := make([]int64, 0, len(ids))
	for _, s := range ids {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil || n <= 0 || n >= im.stat.Size/blockBytes {
			return nil, errUnverified
		}
		out = append(out, n)
	}
	return out, nil
}

func (im hostImage) state(entries map[string]inodeEntry) (int64, error) {
	e, ok := entries["state.json"]
	if !ok || e.dir {
		return 0, errUnverified
	}
	b, err := im.blocks(e.num)
	if err != nil || len(b) != 1 {
		return 0, errUnverified
	}
	return b[0], nil
}

func (im hostImage) snapshot(j hostJob, root inodeEntry, state int64) (hostBaseline, error) {
	b := hostBaseline{Job: j, Device: uint64(im.stat.Dev), Inode: im.stat.Ino, Size: im.stat.Size, Allocated: im.stat.Blocks * 512, State: state, Blocks: make([]byte, (im.stat.Size/blockBytes+7)/8)}
	queue := []inodeEntry{root}
	seen := map[string]bool{}
	for len(queue) > 0 {
		e := queue[0]
		queue = queue[1:]
		if seen[e.num] {
			continue
		}
		seen[e.num] = true
		if e.dir {
			children, err := im.list(e.num)
			if err != nil {
				return b, err
			}
			for _, child := range children {
				queue = append(queue, child)
			}
		}
		ids, err := im.blocks(e.num)
		if err != nil {
			return b, err
		}
		for _, id := range ids {
			if id == state || b.has(id) {
				return b, errUnverified
			}
			b.Blocks[id/8] |= 1 << uint(id%8)
			b.TargetBytes += blockBytes
		}
	}
	if err := im.check(b, state, false); err != nil {
		return b, err
	}
	b.Captured = time.Now().UTC()
	if !b.valid(j) {
		return b, errUnverified
	}
	return b, nil
}

func (b hostBaseline) has(id int64) bool { return b.Blocks[id/8]&(1<<uint(id%8)) != 0 }

// SEEK_DATA/SEEK_HOLE on Linux. Count the exact net allocation separately:
// successful discard or free space inside the image alone is insufficient.
func (im hostImage) check(b hostBaseline, state int64, after bool) error {
	s := im.stat
	if b.Device != uint64(s.Dev) || b.Inode != s.Ino || b.Size != s.Size || state <= 0 || state >= s.Size/blockBytes || b.State <= 0 || b.State >= s.Size/blockBytes {
		return errUnverified
	}
	// FITRIM can also discard previously freed blocks outside this volume.
	// Require the full net decrease AND every target hole. Only the bound
	// target allocation is credited, never the whole filesystem delta.
	if after && (b.Allocated-s.Blocks*512 < b.TargetBytes || state != b.State && !b.has(state)) {
		return errUnverified
	}
	var count int64
	for id := int64(0); id < s.Size/blockBytes; id++ {
		if !b.has(id) && id != b.State {
			continue
		}
		if b.has(id) {
			count += blockBytes
		}
		wantHole := after && id != state
		whence := 3
		if wantHole {
			whence = 4
		}
		pos, err := im.f.Seek(id*blockBytes, whence)
		if err != nil || pos != id*blockBytes {
			return errUnverified
		}
	}
	var end syscall.Stat_t
	if count != b.TargetBytes || syscall.Fstat(int(im.f.Fd()), &end) != nil || end.Blocks != s.Blocks {
		return errUnverified
	}
	return nil
}

func (k Kubernetes) observeMeter(ctx context.Context, ns, path string, j hostJob) error {
	if runtime.GOOS != "linux" {
		return errUnverified
	}
	var r hostRelease
	if done, err := k.meterRead(ctx, ns, j.Name+"-post", &r); err != nil || done {
		return err
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	im := hostImage{ctx: ctx, f: f}
	if syscall.Fstat(int(f.Fd()), &im.stat) != nil || im.stat.Mode&syscall.S_IFMT != syscall.S_IFREG || im.stat.Size <= 0 || im.stat.Size > 4<<30 || im.stat.Size%blockBytes != 0 {
		return errUnverified
	}
	stats, err := im.debug("stats")
	if err != nil || !blockSize.MatchString(stats) {
		return errUnverified
	}
	root, err := im.list("2")
	if err != nil {
		return err
	}
	state, err := im.state(root)
	if err != nil {
		return err
	}
	volume, exists := root[j.Handle]
	var b hostBaseline
	found, err := k.meterRead(ctx, ns, j.Name+"-pre", &b)
	if err != nil {
		return err
	}
	if !found {
		if !exists || !volume.dir {
			return errUnverified
		}
		pv, err := k.get(ctx, "pv", j.PV)
		if err != nil || pv.Metadata.DeletionTimestamp != nil || pv.Status.Phase != "Bound" || pv.Spec.ClaimRef.Namespace != k.Namespace || pv.Spec.ClaimRef.UID+"/"+pv.Metadata.UID != j.Volume || pv.Spec.CSI.Driver != "hostpath.csi.k8s.io" || pv.Spec.CSI.VolumeHandle != j.Handle {
			return errUnverified
		}
		b, err = im.snapshot(j, volume, state)
		if err != nil {
			return fmt.Errorf("baseline: %w", err)
		}
		log.Printf("%s original allocation %d host %d", j.Name, b.TargetBytes, b.Allocated)
		return k.createEvidence(ctx, ns, j.Name+"-pre", b)
	}
	if exists {
		return nil
	}
	if !b.valid(j) {
		return errUnverified
	}
	var c CSIReclamationReceipt
	found, err = k.meterRead(ctx, ns, j.Name+"-csi", &c)
	if err != nil {
		return err
	}
	if !found {
		c, err = k.ObserveHostPathReclamation(ctx, j.request())
		if err != nil || !c.confirms(j.request(), time.Now()) || c.CompletedAt.Before(b.Captured) {
			return errUnverified
		}
		log.Printf("%s CSI complete, physical release pending", j.Name)
		return k.createEvidence(ctx, ns, j.Name+"-csi", c)
	}
	if err = im.check(b, state, true); err != nil {
		return err
	}
	r = hostRelease{Job: j, Event: c.EventID, Baseline: b.digest(), Remaining: im.stat.Blocks * 512, ExcludedBytes: b.Allocated - im.stat.Blocks*512 - b.TargetBytes, At: time.Now().UTC()}
	if !b.confirms(r, c, time.Now()) {
		return errUnverified
	}
	log.Printf("%s physical release %d host %d", j.Name, b.TargetBytes, r.Remaining)
	return k.createEvidence(ctx, ns, j.Name+"-post", r)
}
