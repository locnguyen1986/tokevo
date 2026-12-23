//go:build unix

package launcher

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// pgAccount is the account PostgreSQL runs as. PostgreSQL refuses to run as
// root, which is what a container or a sandbox usually is, so there it runs
// as `postgres` or `nobody`. Nil keeps the current user.
type pgAccount struct {
	uid, gid uint32
	name     string
}

func postgresAccount() (*pgAccount, error) {
	if os.Geteuid() != 0 {
		return nil, nil //nolint:nilnil // nil is "the current user"
	}
	for _, name := range []string{"postgres", "nobody"} {
		u, err := user.Lookup(name)
		if err != nil {
			continue
		}
		uid, err1 := strconv.ParseUint(u.Uid, 10, 32)
		gid, err2 := strconv.ParseUint(u.Gid, 10, 32)
		if err1 == nil && err2 == nil && uid != 0 {
			return &pgAccount{uint32(uid), uint32(gid), name}, nil
		}
	}
	return nil, errors.New("PostgreSQL cannot run as root and this system has neither a postgres nor a nobody user; run as a normal user")
}

// own lets the account reach dir (below home) and gives it dir's contents.
// home itself becomes traversable but not listable; every secret in it is
// its own 0600 file owned by root.
func (a *pgAccount) own(home, dir string) error {
	if a == nil {
		return nil
	}
	if err := os.Chmod(home, 0o711); err != nil { //nolint:gosec // G302: traverse only
		return err
	}
	if err := os.Lchown(dir, int(a.uid), int(a.gid)); err != nil {
		return err
	}
	for p := filepath.Dir(home); ; p = filepath.Dir(p) {
		info, err := os.Stat(p)
		if err != nil {
			return err
		}
		if info.Mode().Perm()&0o001 == 0 {
			return fmt.Errorf("the user %q that PostgreSQL runs as cannot enter %s; choose a home outside it (for root, /var/lib/tokevo)", a.name, p)
		}
		if p == filepath.Dir(p) {
			return nil
		}
	}
}

// runs reports whether pid is a live process started as path.
func runs(pid int, path string) bool {
	if raw, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid)); err == nil {
		// Empty for a process that has exited and was not collected yet.
		return strings.HasPrefix(string(raw), path+"\x00")
	}
	// macOS has no /proc.
	out, err := exec.Command("ps", "-ww", "-o", "args=", "-p", strconv.Itoa(pid)).Output() //nolint:gosec,noctx // G204: a fixed program and a number
	args := strings.TrimSpace(string(out))
	return err == nil && (args == path || strings.HasPrefix(args, path+" "))
}

func (a *pgAccount) apply(cmd *exec.Cmd) {
	// Its own process group: a Ctrl-C in the terminal reaches the launcher,
	// which stops the services before their database.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if a != nil {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: a.uid, Gid: a.gid}
	}
}
