package update

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/Hale-Linux/memo-package/updater/release"
)

// Use lays the newest good version over the Memo of the image. It runs once, before
// anybody can log in. When none is good, the image's own stays.
func (u *Updater) Use(ctx context.Context) error {
	if _, err := os.Stat(u.path(inUse)); err == nil {
		return nil // done since the computer started
	}
	image := release.VersionOf(u.path(Image))
	st := u.state()
	for _, v := range u.versions() {
		if image != "" && compare(v, image) <= 0 {
			break // the image has caught up
		}
		if slices.Contains(st.Bad, v) || !u.fits(v) {
			continue
		}
		dir := u.path(Dir + "/" + v)
		if u.Try != nil && st.Good[v] != u.system() {
			if err := u.Try(ctx, dir); err != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				fmt.Fprintf(os.Stderr, "hale-memo-update: %s does not start, it is given up: %v\n", v, err)
				st.Bad = append(st.Bad, v)
				if err := u.save(st); err != nil {
					return err
				}
				continue
			}
			st.Good[v] = u.system()
			if err := u.save(st); err != nil {
				return err
			}
		}
		if err := u.Mount(dir, u.path(Image)); err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(u.path(inUse)), 0o755); err != nil {
			return err
		}
		fmt.Fprintln(os.Stderr, "hale-memo-update: Memo", v)
		return os.WriteFile(u.path(inUse), []byte(v+"\n"), 0o644)
	}
	return nil
}

// fits: the system can also have gone back to an older one.
func (u *Updater) fits(v string) bool {
	var m release.Manifest
	raw, err := os.ReadFile(u.path(Dir + "/" + v + ".json"))
	return err == nil && json.Unmarshal(raw, &m) == nil && m.Hale > 0 && m.Hale <= u.hale()
}

func bind(from, to string) error {
	if err := syscall.Mount(from, to, "", syscall.MS_BIND, ""); err != nil {
		return fmt.Errorf("mounting %s: %w", from, err)
	}
	const flags = syscall.MS_REMOUNT | syscall.MS_BIND | syscall.MS_RDONLY | syscall.MS_NOSUID | syscall.MS_NODEV
	if err := syscall.Mount("", to, "", flags, ""); err != nil {
		return errors.Join(fmt.Errorf("mounting %s read-only: %w", from, err), syscall.Unmount(to, 0))
	}
	return nil
}

const xattr = "security.selinux"

// label gives the files the SELinux labels of the Memo in the image, file by file, and
// those of its folder where it has no such file. Without SELinux there is nothing to do.
func label(dir, image string) error {
	of := func(path string) []byte {
		buf := make([]byte, 256)
		n, err := syscall.Getxattr(path, xattr, buf)
		if err != nil {
			return nil
		}
		return buf[:n]
	}
	common := of(image)
	if common == nil {
		return nil
	}
	return filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.Type()&fs.ModeSymlink != 0 {
			return err // a link is followed, its own label does not matter
		}
		name, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		want := of(filepath.Join(image, name))
		if want == nil {
			want = common
		}
		err = syscall.Setxattr(p, xattr, want, 0)
		if errors.Is(err, syscall.ENOTSUP) {
			return nil
		}
		return err
	})
}

const (
	nobody   = 65534
	tryLimit = 90 * time.Second
)

// try starts the Memo in dir as nobody, with a home of its own, and waits until it
// says that it answers, as it says it to the service manager.
func try(ctx context.Context, dir string) error {
	ctx, cancel := context.WithTimeout(ctx, tryLimit)
	defer cancel()
	home, err := os.MkdirTemp("", "hale-memo-try-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(home)
	ready, err := net.ListenUnixgram("unixgram", &net.UnixAddr{Name: filepath.Join(home, "ready"), Net: "unixgram"})
	if err != nil {
		return err
	}
	defer ready.Close()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "memo-backend"), "--headless")
	cmd.Dir = home
	cmd.Env = []string{"HOME=" + home, "XDG_RUNTIME_DIR=" + home, "PATH=/usr/bin:/bin", "LANG=C.UTF-8", "MEMO_TELEMETRY=off",
		"NOTIFY_SOCKET=" + filepath.Join(home, "ready"), "MEMO_LOCAL_TOKEN_FILE=" + filepath.Join(home, "memo", "token"), "MEMO_CATALOG_PRELOAD=needed"}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if os.Getuid() == 0 {
		cmd.SysProcAttr.Credential = &syscall.Credential{Uid: nobody, Gid: nobody}
		if err := errors.Join(os.Chown(home, nobody, nobody), os.Chown(filepath.Join(home, "ready"), nobody, nobody)); err != nil {
			return err
		}
	}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM) }
	cmd.WaitDelay = 10 * time.Second
	said := &tail{}
	cmd.Stdout, cmd.Stderr = said, said
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	answers := make(chan struct{})
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := ready.Read(buf)
			if err != nil {
				return
			}
			for lines := bufio.NewScanner(strings.NewReader(string(buf[:n]))); lines.Scan(); {
				if lines.Text() == "READY=1" {
					close(answers)
					return
				}
			}
		}
	}()
	select {
	case <-answers:
		cancel()
		<-ended
		return nil
	case err := <-ended:
		return fmt.Errorf("it ended before it answered: %v: %s", err, said)
	}
}

// tail keeps the end of what a program says.
type tail struct{ last []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.last = append(t.last, p...)
	if len(t.last) > 600 {
		t.last = t.last[len(t.last)-600:]
	}
	return len(p), nil
}

func (t *tail) String() string { return strings.TrimSpace(string(t.last)) }
