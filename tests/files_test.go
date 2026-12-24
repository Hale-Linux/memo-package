package tests

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

type words struct{ TR, EN string }

// check holds texts to the rules of the brand: both languages, whole sentences without
// shouting, no internal names.
func (w words) check(t *testing.T, what string) {
	t.Helper()
	for _, s := range []string{w.TR, w.EN} {
		if s == "" || s != strings.TrimSpace(s) || strings.ContainsAny(s, "!<>") {
			t.Errorf("%s: %q", what, s)
		}
		for _, bad := range []string{"lütfen", "please", "haled", "backend", "arka uç"} {
			if strings.Contains(strings.ToLower(s), bad) {
				t.Errorf("%s says %q", what, bad)
			}
		}
	}
	if w.TR == w.EN && strings.Contains(w.TR, " ") {
		t.Errorf("%s is not translated: %q", what, w.TR)
	}
}

func TestSetupChoices(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join(tree(t), "usr/lib/memo/setup.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Version int
		Choices []struct {
			Mode               string
			Fields             []string
			Name, Text, Detail words
		}
		Free struct {
			Provider, Name, Model string
			TermsURL              string `json:"terms_url"`
		}
		Providers []struct {
			ID, Name, Model string
			Free            *bool
			Text            words
			KeyURL          string   `json:"key_url"`
			KeyPrefixes     []string `json:"key_prefixes"`
		}
		Services []struct {
			ID, Name, Agent string
			DuringInstall   *bool `json:"during_install"`
			Text            words
		}
		Agents []struct {
			ID, Name, Source, Command string
			Text                      words
		}
		Models []struct {
			ID, Name, Repo, File string
			Bytes                int64
			DownloadBytes        int64 `json:"download_bytes"`
			MemoryMB             int   `json:"memory_mb"`
			GraphicsMB           int   `json:"graphics_mb"`
			Text                 words
		}
	}
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	modes := map[string]string{"free": "", "key": "provider api_key", "subscription": "service", "local": "model", "agents": "agents", "later": ""}
	if s.Version != 1 || len(s.Choices) != len(modes) {
		t.Errorf("version %d, %d choices", s.Version, len(s.Choices))
	}
	for _, c := range s.Choices {
		fields, known := modes[c.Mode]
		if !known || strings.Join(c.Fields, " ") != fields {
			t.Errorf("%s asks for %v", c.Mode, c.Fields)
		}
		c.Name.check(t, c.Mode+" name")
		c.Text.check(t, c.Mode+" text")
		if c.Mode != "later" {
			c.Detail.check(t, c.Mode+" detail")
		}
	}
	link := func(what, address string) {
		if u, err := url.Parse(address); err != nil || u.Scheme != "https" || u.Host == "" {
			t.Errorf("%s: %q", what, address)
		}
	}
	link("free", s.Free.TermsURL)
	if s.Free.Provider == "" || s.Free.Name == "" || s.Free.Model == "" {
		t.Errorf("free: %+v", s.Free)
	}
	ids := map[string]bool{}
	for _, p := range s.Providers {
		if ids[p.ID] || p.ID == "" || p.Name == "" || p.Model == "" || p.Free == nil || len(p.KeyPrefixes) == 0 {
			t.Errorf("provider: %+v", p)
		}
		ids[p.ID] = true
		p.Text.check(t, p.ID)
		link(p.ID, p.KeyURL)
	}
	agents := map[string]bool{}
	for _, a := range s.Agents {
		if agents[a.ID] || a.ID == "" || a.Name == "" || a.Command == "" {
			t.Errorf("agent: %+v", a)
		}
		agents[a.ID] = true
		a.Text.check(t, a.ID)
		link(a.ID, a.Source)
	}
	for _, o := range s.Services {
		if o.ID == "" || o.Name == "" || o.DuringInstall == nil || o.Agent != "" && (!agents[o.Agent] || *o.DuringInstall) {
			t.Errorf("service: %+v", o)
		}
		o.Text.check(t, o.ID)
		// Nothing installs a program because of this field. Memo's welcome knows by it
		// that it has to ask before it does.
		if o.ID == "claude" && o.Agent != "claude-code" {
			t.Error("the welcome would sign in to Claude without saying what it installs")
		}
	}
	if len(s.Agents) == 0 || len(s.Services) == 0 {
		t.Error("no agent or no service")
	}
	last := int64(0)
	for _, m := range s.Models {
		if ids[m.ID] || m.ID == "" || m.Name == "" || !strings.Contains(m.Repo, "/") || !strings.HasSuffix(m.File, ".gguf") {
			t.Errorf("model: %+v", m)
		}
		ids[m.ID] = true
		m.Text.check(t, m.ID)
		// The file has to fit beside the desktop, and the list goes from small to large.
		if m.Bytes <= last || m.Bytes > int64(m.MemoryMB)*1024*1024/2 || m.DownloadBytes <= m.Bytes {
			t.Errorf("%s: %d bytes, %d to download, for a computer with %d MB", m.ID, m.Bytes, m.DownloadBytes, m.MemoryMB)
		}
		if m.GraphicsMB > 0 && m.Bytes > int64(m.GraphicsMB)*1024*1024*3/4 {
			t.Errorf("%s: %d bytes for a graphics card with %d MB", m.ID, m.Bytes, m.GraphicsMB)
		}
		last = m.Bytes
	}
	if len(s.Models) == 0 || s.Models[0].MemoryMB > 7600 || s.Models[0].GraphicsMB > 0 {
		t.Error("no model for an ordinary computer with 8 GB")
	}
}

// What scripts/patches.sh wrote last. A commit that got another title leaves its old patch behind:
// the numbers tell.
func TestPatches(t *testing.T) {
	address := regexp.MustCompile(`[\w.+-]+@(?:[\w-]+\.)+[a-z]{2,}`)
	changed := regexp.MustCompile(`(?m)^diff --git a/.* b/(.*)$`)
	forTests := regexp.MustCompile(`_test\.go$|/testdata/|^internal/(e2e|testdesk)/|^frontend/test/`)
	for _, folder := range []string{"../patches", "../patches/tests"} {
		names, err := filepath.Glob(folder + "/*.patch")
		if err != nil || len(names) == 0 {
			t.Skip("the patches are not here")
		}
		for i, path := range names {
			name, text := filepath.Base(path), read(t, path)
			if !strings.HasPrefix(name, fmt.Sprintf("%04d-", i+1)) {
				t.Errorf("patch %d of %d is %s", i+1, len(names), name)
			}
			for _, found := range address.FindAllString(text, -1) {
				if !strings.HasSuffix(sender, "<"+found+">") && !strings.Contains(found, "@example.") {
					t.Errorf("%s: %s belongs to somebody", name, found)
				}
			}
			for _, file := range changed.FindAllStringSubmatch(text, -1) {
				document := strings.HasSuffix(file[1], ".md") && !strings.HasPrefix(file[1], "internal/")
				if document || forTests.MatchString(file[1]) != strings.HasSuffix(folder, "tests") {
					t.Errorf("%s/%s changes %s", folder, name, file[1])
				}
			}
		}
	}
}

func TestInstalledFiles(t *testing.T) {
	root := tree(t)
	for path, target := range map[string]string{
		"usr/bin/memo":       "../lib/memo/memo-backend",
		"usr/lib/memo/setup": "memo-backend",
	} {
		if got, err := os.Readlink(filepath.Join(root, path)); err != nil || got != target {
			t.Errorf("%s leads to %q: %v", path, got, err)
		}
	}
	var size int64
	for _, part := range []string{"usr/lib/memo", "usr/lib/systemd/user/memo.service", "usr/lib/systemd/user/memo.timer",
		"usr/lib/systemd/user/memo.slice", "usr/share/applications/com.memo.memo_flutter.desktop",
		"usr/share/icons/hicolor/scalable/apps/memo.svg", "usr/share/licenses/memo", "usr/libexec/hale/hale-memo-update"} {
		for path := range files(t, filepath.Join(root, part)) {
			info, err := os.Lstat(path)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().IsRegular() {
				size += info.Size()
			}
			if info.Mode()&os.ModeSymlink == 0 && info.Mode().Perm()&0o022 != 0 {
				t.Errorf("%s can be changed by others: %s", path, info.Mode())
			}
		}
	}
	t.Logf("%.1f MB", float64(size)/1e6)
	if size > 240e6 {
		t.Errorf("Memo takes %d bytes of the image, more than 240 MB", size)
	}
	for _, path := range []string{"updated-by-system", "config/config.yaml", "memo_flutter", "lib/libapp.so", "data/icudtl.dat", "version",
		"../../share/licenses/memo/CLIProxyAPI", "../systemd/system/hale-memo.service", "../systemd/system/hale-memo-update.timer",
		"../systemd/user/memo-agents.timer", "../../share/fish/vendor_conf.d/memo-agents.fish"} {
		if _, err := os.Stat(filepath.Join(root, "usr/lib/memo", path)); err != nil {
			t.Error(err)
		}
	}
}

func TestUnits(t *testing.T) {
	root := tree(t)
	service, timer, slice := unit(t, root, "memo.service"), unit(t, root, "memo.timer"), unit(t, root, "memo.slice")
	for key, want := range map[string]string{
		"Service.Type": "notify", "Service.NoNewPrivileges": "yes", "Service.Slice": "memo.slice",
		"Service.RuntimeDirectory": "memo", "Service.ExecStart": "/usr/lib/memo/memo-backend --headless",
	} {
		if got := strings.Join(service[key], " "); got != want {
			t.Errorf("%s=%s, want %s", key, got, want)
		}
	}
	env := strings.Join(service["Service.Environment"], " ")
	for _, want := range []string{"KORTEKS_OS_MODE=1", "KORTEKS_SYSD_SOCKET=/run/hale/sysd.sock", "MEMO_LOCAL_TOKEN_FILE=%t/memo/token"} {
		if !strings.Contains(env, want) {
			t.Errorf("the service does not set %s", want)
		}
	}
	if len(slice["Slice.MemoryHigh"]) == 0 || len(timer["Timer.OnActiveSec"]) == 0 {
		t.Error("no memory limit or no delay after login")
	}
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skip("systemd-analyze is not here")
	}
	dir := filepath.Join(root, "usr/lib/systemd/user")
	cmd := exec.Command("systemd-analyze", "--user", "--man=no", "--recursive-errors=no", "verify",
		filepath.Join(dir, "memo.service"), filepath.Join(dir, "memo.timer"), filepath.Join(dir, "memo.slice"))
	cmd.Env = append(os.Environ(), "SYSTEMD_UNIT_PATH="+dir+":", "XDG_RUNTIME_DIR="+t.TempDir())
	out, _ := cmd.CombinedOutput()
	for line := range strings.Lines(string(out)) {
		if strings.Contains(line, "memo.") && !strings.Contains(line, "memo-backend is not executable") && !strings.Contains(line, "No such file") {
			t.Error(strings.TrimSpace(line))
		}
	}
}

// The units that fetch a newer Memo and the agents. Which ones the image enables is said in
// the README.
func TestUnitsForUpdatesAndAgents(t *testing.T) {
	root := tree(t)
	if _, err := exec.LookPath("systemd-analyze"); err != nil {
		t.Skip("systemd-analyze is not here")
	}
	for kind, names := range map[string][]string{
		"system": {"hale-memo.service", "hale-memo-update.service", "hale-memo-update.timer"},
		"user":   {"memo-agents.service", "memo-agents.timer"},
	} {
		dir := filepath.Join(root, "usr/lib/systemd", kind)
		args := []string{"--" + kind, "--man=no", "--recursive-errors=no", "verify"}
		for _, name := range names {
			args = append(args, filepath.Join(dir, name))
		}
		cmd := exec.Command("systemd-analyze", args...)
		cmd.Env = append(os.Environ(), "SYSTEMD_UNIT_PATH="+dir+":", "XDG_RUNTIME_DIR="+t.TempDir())
		out, _ := cmd.CombinedOutput()
		for line := range strings.Lines(string(out)) {
			if strings.Contains(line, "memo") && !strings.Contains(line, "is not executable") && !strings.Contains(line, "No such file") {
				t.Error(strings.TrimSpace(line))
			}
		}
	}
}

func TestLauncher(t *testing.T) {
	path := filepath.Join(tree(t), "usr/share/applications/com.memo.memo_flutter.desktop")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Exec=memo gui\n", "Icon=memo\n", "Comment[tr]=", "GenericName[tr]="} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("the launcher lacks %q", want)
		}
	}
	if tool, err := exec.LookPath("desktop-file-validate"); err == nil {
		if out, err := exec.Command(tool, path).CombinedOutput(); err != nil {
			t.Errorf("%s", out)
		}
	}
}
