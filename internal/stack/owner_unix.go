package stack

import (
	"os"
	"syscall"
)

// keepOwner stops a root-run server from taking over the user's files.
func keepOwner(f *os.File, old os.FileInfo) error {
	st, ok := old.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}
	if int(st.Uid) == os.Geteuid() && int(st.Gid) == os.Getegid() {
		return nil
	}
	err := f.Chown(int(st.Uid), int(st.Gid))
	if err != nil && int(st.Uid) == os.Geteuid() {
		return nil // still our file, only the group could not be kept
	}
	return err
}
