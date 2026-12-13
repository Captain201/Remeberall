package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// prepareDataDir runs as root (when started as root): it makes sure DATA_DIR exists and belongs to runUID.
// The container has CHOWN, SETUID and SETGID but not DAC_OVERRIDE, so root cannot write into a folder that
// already belongs to another user. Folders are therefore only created here when DATA_DIR is new or root-owned;
// the subfolders are created by ensureDataSubdirs AFTER dropping to runUID.
func prepareDataDir(dir string) error {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	if os.Getuid() != 0 {
		return nil
	}
	if st, err := os.Stat(dir); err == nil {
		if sys, ok := st.Sys().(*syscall.Stat_t); ok && int(sys.Uid) == runUID {
			return nil // already ours (for example an operator ran chown 10001:10001): nothing to hand over
		}
	}
	return filepath.WalkDir(dir, func(p string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Lchown(p, runUID, runUID)
	})
}

// ensureDataSubdirs creates the standard subfolders as the unprivileged user.
func ensureDataSubdirs(dir string) error {
	for _, sub := range []string{"files", "backups"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o750); err != nil {
			return err
		}
	}
	return nil
}

// dropPrivileges makes the process an ordinary user. Called before the database or any listener is opened.
// When not started as root (local development) it does nothing.
func dropPrivileges() error {
	if os.Getuid() != 0 {
		return nil
	}
	if err := syscall.Setgroups([]int{}); err != nil {
		return err
	}
	if err := syscall.Setgid(runUID); err != nil {
		return err
	}
	return syscall.Setuid(runUID)
}

// dropToOwnerOf makes a command-line tool (`basana user`, `basana backup`) run as the user that owns the
// database, when started as root. Otherwise files it creates (the -wal and -shm files, backups) would belong
// to root and the server, running as an ordinary user, could no longer open them. The first of the paths that
// exists decides. If that owner is root, nothing changes.
func dropToOwnerOf(paths ...string) error {
	if os.Getuid() != 0 {
		return nil
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil {
			continue
		}
		sys, ok := st.Sys().(*syscall.Stat_t)
		if !ok || sys.Uid == 0 {
			return nil
		}
		if err := syscall.Setgroups([]int{}); err != nil {
			return err
		}
		if err := syscall.Setgid(int(sys.Gid)); err != nil {
			return err
		}
		return syscall.Setuid(int(sys.Uid))
	}
	return nil
}

// giveSideFilesToOwner: when root opened the database while the server was stopped, SQLite may have created the
// -wal and -shm files as root. Hand them to the database's owner so the server can open them later.
func giveSideFilesToOwner(dbPath string) {
	if os.Getuid() != 0 {
		return
	}
	st, err := os.Stat(dbPath)
	if err != nil {
		return
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok || sys.Uid == 0 {
		return
	}
	for _, p := range []string{dbPath + "-wal", dbPath + "-shm"} {
		os.Lchown(p, int(sys.Uid), int(sys.Gid)) // missing files are fine: SQLite removes them on a clean close
	}
}
