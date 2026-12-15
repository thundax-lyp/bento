// Command hostpath-reclaim runs on the dedicated fuse2fs storage node.
// It never consumes user paths or marks an application deletion complete.
package main

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

const root = "/var/lib/csi-hostpath-data"
const image = "/tmp/test.ext4"

// Validate the open descriptor, not just the current path. A detached mount
// must never redirect FITRIM to the node's underlying root filesystem.
func matches(mounts, fdinfo string) bool {
	for line := range strings.SplitSeq(mounts, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 10 || fields[3] != "/" || fields[4] != root {
			continue
		}
		if strings.Contains("\n"+fdinfo, "\nmnt_id:\t"+fields[0]+"\n") &&
			strings.Contains(line, " - fuse.ext4 "+image+" ") {
			return true
		}
	}
	return false
}

func reclaim(dir *os.File) error {
	mounts, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return err
	}
	info, err := os.ReadFile(fmt.Sprintf("/proc/self/fdinfo/%d", dir.Fd()))
	if err != nil {
		return err
	}
	if !matches(string(mounts), string(info)) {
		return errors.New("expected dedicated fuse.ext4 mount")
	}
	// Linux x86-64 FITRIM = _IOWR('X', 121, struct fstrim_range).
	span := [3]uint64{0, ^uint64(0), 0}
	if _, _, errno := syscall.Syscall(syscall.SYS_IOCTL, dir.Fd(), 0xc0185879, uintptr(unsafe.Pointer(&span))); errno != 0 {
		return errno
	}
	return nil
}

type watcher struct{ last, next time.Time }

func (w *watcher) reconcile(now, modified time.Time, trim func() error) error {
	// CSI removes the volume directory and atomically replaces state.json.
	// Reconcile on startup and periodically too, including delayed closes.
	if modified.Equal(w.last) && now.Before(w.next) {
		return nil
	}
	if err := trim(); err != nil {
		return err
	}
	w.last, w.next = modified, now.Add(5*time.Minute)
	log.Printf("hostpath discard completed, directory mtime=%s", modified.UTC())
	return nil
}

func main() {
	dir, err := os.Open(root)
	if err != nil {
		log.Fatal(err)
	}
	defer dir.Close()
	var w watcher
	for {
		st, err := dir.Stat()
		if err != nil {
			log.Fatal(err)
		}
		if err = w.reconcile(time.Now(), st.ModTime(), func() error { return reclaim(dir) }); err != nil {
			log.Printf("hostpath discard pending: %v", err)
			time.Sleep(5 * time.Second)
			continue
		}
		time.Sleep(time.Second)
	}
}
