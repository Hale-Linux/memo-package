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
	k.commit(k.memo, "Memo", "Memo <memo@example.org>", "chat.go", lines(nil), "chat_test.go", lines(nil), "handoff.md", lines(nil),
		"docs/Özellikler.md", lines(nil), "internal/skill/SKILL.md", lines(nil))
	write(t, filepath.Join(k.pack, "patches/BASE"), k.release("v1.0.0")+"\n", 0o644)
	k.git(k.memo, "clone", "-q", k.memo, k.clone)
	k.commit(k.clone, "The desktop", somebody, "chat.go", lines(map[int]string{3: "line 3 on the desktop"}),
		"handoff.md", lines(map[int]string{20: "what the next one has to know"}),
		"docs/Özellikler.md", lines(map[int]string{7: "the desktop"}), "internal/skill/SKILL.md", lines(map[int]string{7: "the desktop"}))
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
		if strings.Contains(text, "example.org") || strings.Contains(text, "handoff") || strings.Contains(text, "docs/") {
			t.Errorf("%s has an address or a document in it:\n%s", filepath.Base(path), text)
		}
	}
	other := filepath.Join(t.TempDir(), "other")
	k.git(k.memo, "clone", "-q", k.memo, other)
	k.git(other, append([]string{"am", "-q", "--3way"}, program...)...)
	// Memo builds what lies below internal/ into the program, a document too.
	if got := k.git(other, "diff", "--name-only", "v1.0.0"); got != "chat.go\ninternal/skill/SKILL.md\nkey.go" {
		t.Errorf("the program has changes in %q", got)
	}
	if len(tests) > 0 {
		k.git(other, append([]string{"am", "-q", "--3way"}, tests...)...)
	}
	k.git(other, "fetch", "-q", k.clone, "main")
	if got := k.git(other, "-c", "core.quotePath=false", "diff", "--name-only", "FETCH_HEAD"); got != "docs/Özellikler.md\nhandoff.md" {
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

// A `git am` that stopped has only some of the changes in the clone, and nothing there looks open.
func TestAnUnfinishedClone(t *testing.T) {
	k := keep(t)
	before, program, tests := k.base(), len(k.series(".")), len(k.series("tests"))
	k.git(k.clone, "reset", "-q", "--hard", "v1.0.0")
	never := filepath.Join(t.TempDir(), "never.patch")
	write(t, never, "From 0000000000000000000000000000000000000000 Mon Sep 17 00:00:00 2001\n"+sender+
		"\nDate: Thu, 24 Dec 2026 12:00:00 +0300\nSubject: [PATCH] Never fits\n\n---\n"+
		"diff --git a/nowhere b/nowhere\nindex 1111111..2222222 100644\n--- a/nowhere\n+++ b/nowhere\n@@ -1 +1 @@\n-a\n+b\n", 0o644)
	if out, err := k.command(k.clone, "git", "am", "-q", "--3way", k.series(".")[0], never); err == nil {
		t.Fatalf("it fits: %s", out)
	}
	if got := k.git(k.clone, "status", "--porcelain"); got != "" || k.changes("v1.0.0") != "The desktop" {
		t.Fatalf("not the case that is meant: %q, %s", got, k.changes("v1.0.0"))
	}
	for _, script := range []string{"newer-memo.sh", "patches.sh"} {
		if out, err := k.script(script, k.clone, k.memo); err == nil || !strings.Contains(out, "not finished") {
			t.Errorf("%s: %v, %q", script, err, out)
		}
	}
	if k.base() != before || len(k.series(".")) != program || len(k.series("tests")) != tests {
		t.Errorf("on %s now, %d patches and %d for the tests", k.base(), len(k.series(".")), len(k.series("tests")))
	}
}

// A release of Hale takes the newest tag like v1.2.3 (image/release/newest.sh), never the branch.
func TestNewerMemoIsTheNewestTag(t *testing.T) {
	k := keep(t)
	k.commit(k.memo, "Better", "Memo <memo@example.org>", "chat.go", lines(map[int]string{12: "better"}))
	want := k.release("v1.1.0")
	k.commit(k.memo, "Not ready", "Memo <memo@example.org>", "chat.go", lines(map[int]string{12: "better", 14: "not ready"}))
	k.release("v1.2.0-test")
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := k.base(); got != want {
		t.Errorf("the changes stand on %s, a release takes %s", got, want)
	}
	if got := k.changes("v1.1.0"); got != both {
		t.Errorf("on the newest tag: %s", got)
	}
}

func TestNewerMemoWithoutTheChanges(t *testing.T) {
	k := keep(t)
	k.commit(k.memo, "Better", "Memo <memo@example.org>", "chat.go", lines(map[int]string{12: "better"}))
	k.release("v1.1.0")
	k.commit(k.memo, "Not ready", "Memo <memo@example.org>", "chat.go", lines(map[int]string{12: "better", 14: "not ready"}))
	k.git(k.memo, "clone", "-q", k.memo, k.clone+"-new")
	k.clone += "-new"
	before := k.base()
	out, err := k.script("newer-memo.sh", k.clone, k.memo)
	if err == nil {
		t.Errorf("it takes a clone without the changes: %q", out)
	}
	if got := k.base(); got != before {
		t.Fatalf("it writes %q to patches/BASE", got)
	}
	// What it says is what helps.
	for line := range strings.Lines(out) {
		if help := strings.TrimSpace(line); strings.HasPrefix(help, "git ") {
			if out, err := k.command(k.pack, "bash", "-c", help); err != nil {
				t.Errorf("%s: %v\n%s", help, err, out)
			}
		}
	}
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err != nil {
		t.Fatalf("after what it said: %v\n%s", err, out)
	}
	if got := k.changes("v1.1.0"); got != both+", The key" { // the second one for the tests
		t.Errorf("on the newest tag: %s", got)
	}
}

// Somebody solves a conflict by hand, and before the script runs again there is a still newer Memo.
func TestNewerMemoAfterAConflict(t *testing.T) {
	k := keep(t)
	before := k.base()
	k.commit(k.memo, "Another line 3", "Memo <memo@example.org>", "chat.go", lines(map[int]string{3: "line 3 of 1.1", 12: "better"}))
	k.release("v1.1.0")
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err == nil {
		t.Fatalf("a conflict does not stop it: %s", out)
	}
	if got := k.base(); got != before {
		t.Errorf("patches/BASE is %s before the changes stand there", got)
	}
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err == nil {
		t.Errorf("it goes on over a rebase that is not finished: %s", out)
	}
	write(t, filepath.Join(k.clone, "chat.go"), lines(map[int]string{3: "line 3 of 1.1 on the desktop", 12: "better"}), 0o644)
	k.git(k.clone, "add", "-A")
	k.git(k.clone, "rebase", "--continue")

	k.commit(k.memo, "Better still", "Memo <memo@example.org>", "chat.go", lines(map[int]string{3: "line 3 of 1.1", 12: "better still"}))
	want := k.release("v1.2.0")
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err != nil {
		t.Fatalf("Memo's own changes are taken for those of Hale: %v\n%s", err, out)
	}
	if got := k.base(); got != want {
		t.Errorf("patches/BASE is %s, not %s", got, want)
	}
	if got := k.changes("v1.2.0"); got != both {
		t.Errorf("on the newest tag: %s", got)
	}
}

// The changes may stand on a commit that has no tag yet.
func TestNewerMemoNeverGoesBack(t *testing.T) {
	k := keep(t)
	k.commit(k.memo, "Soon", "Memo <memo@example.org>", "chat.go", lines(map[int]string{12: "soon"}))
	soon := k.git(k.memo, "rev-parse", "main")
	k.git(k.clone, "fetch", "-q", k.memo, "main")
	k.git(k.clone, "rebase", "-q", "FETCH_HEAD", "main")
	write(t, filepath.Join(k.pack, "patches/BASE"), "v1.0.0-1-g"+soon[:8]+" "+soon+"\n", 0o644)
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := k.base(); !strings.HasSuffix(got, " "+soon) || k.changes(soon) != both {
		t.Errorf("the changes stand on %s: %s", got, k.changes(soon))
	}
	want := k.release("v1.1.0")
	if out, err := k.script("newer-memo.sh", k.clone, k.memo); err != nil || k.base() != want {
		t.Errorf("with a tag on the same commit: %s, %v\n%s", k.base(), err, out)
	}
}

// The window lies where Flutter puts it on this kind of computer.
func TestBuildLinksTheWindow(t *testing.T) {
	for machine, folder := range map[string]string{"x86_64": "x64", "aarch64": "arm64"} {
		pack, src, bin := scripts(t), t.TempDir(), t.TempDir()
		window := filepath.Join(src, "frontend/build/linux", folder, "release/bundle")
		write(t, filepath.Join(pack, "updater/go.mod"), "", 0o644)
		write(t, filepath.Join(src, "version"), "v1.0.0\n", 0o644)
		write(t, filepath.Join(src, "LICENSE"), "", 0o644)
		write(t, filepath.Join(src, "scripts/vendor_cliproxy.sh"), "#!/bin/sh\n", 0o755)
		write(t, filepath.Join(window, "memo_flutter"), "", 0o755)
		write(t, filepath.Join(bin, "uname"), "#!/bin/sh\necho "+machine+"\n", 0o755)
		cmd := exec.Command("scripts/build.sh", src)
		cmd.Dir = pack
		cmd.Env = append(os.Environ(), "GO=true", "FLUTTER=true", "PATH="+bin+":"+os.Getenv("PATH"))
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Errorf("%s: %v\n%s", machine, err, out)
		}
		if _, err := os.Stat(filepath.Join(pack, "build/window/memo_flutter")); err != nil {
			t.Errorf("%s: %v", machine, err)
		}
	}
}
