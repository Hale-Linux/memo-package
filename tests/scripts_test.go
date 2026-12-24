package tests

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The scripts that keep the changes to Memo, tried on a Memo of a few files.
type keeping struct {
	*testing.T
	memo, clone, pack string // Memo's own repository, a copy with two changes, a copy of this package
}

const sender = "From: Hale <hale-linux@users.noreply.github.com>"

func (k keeping) command(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_EDITOR=true", "LC_ALL=C",
		"GIT_COMMITTER_NAME=Tester", "GIT_COMMITTER_EMAIL=tester@example.org")
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func (k keeping) git(dir string, args ...string) string {
	k.Helper()
	out, err := k.command(dir, "git", args...)
	if err != nil {
		k.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func (k keeping) script(name string, args ...string) (string, error) {
	return k.command(k.pack, "scripts/"+name, args...)
}

// commit writes the files, given as name and content, and commits them.
func (k keeping) commit(dir, message, author string, contents ...string) {
	k.Helper()
	for i := 0; i < len(contents); i += 2 {
		write(k, filepath.Join(dir, contents[i]), contents[i+1], 0o644)
	}
	k.git(dir, "add", "-A")
	k.git(dir, "commit", "-q", "-m", message, "--author", author)
}

// release is a version of Memo: its commits so far and a tag on them.
func (k keeping) release(tag string) string {
	k.Helper()
	k.git(k.memo, "-c", "user.name=Memo", "-c", "user.email=memo@example.org", "tag", "-a", "-m", tag, tag)
	return tag + " " + k.git(k.memo, "rev-parse", tag+"^{commit}")
}

func (k keeping) base() string {
	return strings.TrimSpace(read(k, filepath.Join(k.pack, "patches/BASE")))
}

// changes are the titles of what stands on top of a commit in the clone.
func (k keeping) changes(on string) string {
	k.Helper()
	return strings.ReplaceAll(k.git(k.clone, "log", "--reverse", "--format=%s", on+"..main"), "\n", ", ")
}

func write(t testing.TB, path, text string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func read(t testing.TB, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// lines is a file of twenty lines, some of them with another text.
func lines(other map[int]string) string {
	var b strings.Builder
	for i := 1; i <= 20; i++ {
		text, ok := other[i]
		if !ok {
			text = fmt.Sprint("line ", i)
		}
		fmt.Fprintln(&b, text)
	}
	return b.String()
}

// scripts is a copy of this package with nothing but its scripts.
func scripts(t testing.TB) string {
	t.Helper()
	pack := t.TempDir()
	found, _ := filepath.Glob("../scripts/*.sh")
	for _, path := range found {
		write(t, filepath.Join(pack, "scripts", filepath.Base(path)), read(t, path), 0o755)
	}
	if len(found) == 0 {
		t.Skip("the scripts are not here")
	}
	return pack
}

const (
	somebody = "Ayşe Nur Örnekoğulları-Uzunsoyadlıoğlu <ayse@example.org>"
	both     = "The desktop, The key"
)

func keep(t *testing.T) keeping {
	k := keeping{T: t, memo: filepath.Join(t.TempDir(), "memo"), clone: filepath.Join(t.TempDir(), "clone"), pack: scripts(t)}
	k.git(t.TempDir(), "init", "-q", "-b", "main", k.memo)
	k.commit(k.memo, "Memo", "Memo <memo@example.org>", "chat.go", lines(nil), "chat_test.go", lines(nil), "handoff.md", lines(nil))
	write(t, filepath.Join(k.pack, "patches/BASE"), k.release("v1.0.0")+"\n", 0o644)
	k.git(k.memo, "clone", "-q", k.memo, k.clone)
	k.commit(k.clone, "The desktop", somebody, "chat.go", lines(map[int]string{3: "line 3 on the desktop"}),
		"handoff.md", lines(map[int]string{20: "what the next one has to know"}))
	k.commit(k.clone, "The key", somebody, "key.go", "a key\n", "chat_test.go", lines(map[int]string{5: "line 5 with a key"}))
	if out, err := k.script("patches.sh", k.clone); err != nil {
		t.Fatalf("patches.sh: %v\n%s", err, out)
	}
	return k
}

// series is what lies in patches/, by the titles.
func (k keeping) series(folder string) []string {
	found, _ := filepath.Glob(filepath.Join(k.pack, "patches", folder, "*.patch"))
	return found
}

// The files are public. What Memo changes all the time and Hale does not need is not in them, and
// what only Memo's tests need is apart: the release line applies patches/*.patch alone.
func TestPatchesFromAClone(t *testing.T) {
	k := keep(t)
	program, tests := k.series("."), k.series("tests")
	if len(program) != 2 || len(tests) != 1 {
		t.Errorf("%d patches and %d for the tests", len(program), len(tests))
	}
	for _, path := range append(program, tests...) {
		text := read(t, path)
		head, _, _ := strings.Cut(text, "\n\n")
		if strings.Count(head, "From: ") != 1 || !strings.Contains(head, "\n"+sender+"\nDate: ") {
			t.Errorf("the head of %s:\n%s", filepath.Base(path), head)
		}
		if strings.Contains(text, "example.org") || strings.Contains(text, "handoff") {
			t.Errorf("%s has an address or a document in it:\n%s", filepath.Base(path), text)
		}
	}
	other := filepath.Join(t.TempDir(), "other")
	k.git(k.memo, "clone", "-q", k.memo, other)
	k.git(other, append([]string{"am", "-q", "--3way"}, program...)...)
	if got := k.git(other, "diff", "--name-only", "v1.0.0"); got != "chat.go\nkey.go" {
		t.Errorf("the program has changes in %q", got)
	}
	if len(tests) > 0 {
		k.git(other, append([]string{"am", "-q", "--3way"}, tests...)...)
	}
	k.git(other, "fetch", "-q", k.clone, "main")
	if got := k.git(other, "diff", "--name-only", "FETCH_HEAD"); got != "handoff.md" {
		t.Errorf("not as in the clone: %q", got)
	}
}

// A clone without the changes must never make the patches look needless.
func TestPatchesFromAnEmptyClone(t *testing.T) {
	k := keep(t)
	before := k.series(".")
	k.git(k.clone, "reset", "-q", "--hard", "v1.0.0")
	out, err := k.script("patches.sh", k.clone)
	if err == nil || strings.Contains(out, "remove") {
		t.Errorf("no changes in the clone: %v, %q", err, out)
	}
	if after := k.series("."); len(after) != len(before) {
		t.Errorf("%d patches of %d are left", len(after), len(before))
	}
}
