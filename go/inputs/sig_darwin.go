package inputs

import (
	"fmt"
	"os"
	"syscall"
	"time"
)

// StatSig is a file's identity and last change as the kernel keeps them: size, mtime, ctime, inode, device. A
// rewrite changes mtime and ctime (ctime cannot be set back), a replacement changes the inode. "" when the file
// changed too recently to trust (racy: within 2 s of this process's start, as git distrusts an index entry as new
// as the index), or when it cannot be stat'ed.
func StatSig(path string) string {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return ""
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return ""
	}
	cutoff := start.Add(-2 * time.Second).UnixNano()
	mt, ct := info.ModTime().UnixNano(), st.Ctimespec.Nano()
	if mt >= cutoff || ct >= cutoff {
		return ""
	}
	return fmt.Sprintf("%d:%d:%d:%d:%d", info.Size(), mt, ct, st.Ino, st.Dev)
}
