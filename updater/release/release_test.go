package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func TestCompare(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{{"5.3.0.9", "5.3.0.10", -1}, {"5.3.0", "5.3.0.0", 0}, {"5.10", "5.9.9", 1}, {"5.3.0.202612240915", "5.3.1.1", -1}} {
		if got := Compare(c.a, c.b); got != c.want {
			t.Errorf("%s %s: %d", c.a, c.b, got)
		}
	}
	for _, bad := range []string{"", "5", "v5.3", "5..3", "../5.3", "5.3-1", "5.3\n"} {
		if ValidVersion(bad) {
			t.Errorf("%q is taken for a version", bad)
		}
	}
}

// What leads out of the folder, or is no plain file, is refused also when it is signed.
func TestUnpack_StaysInside(t *testing.T) {
	for name, h := range map[string]tar.Header{
		"up":            {Name: "../x", Typeflag: tar.TypeReg},
		"absolute":      {Name: "/etc/x", Typeflag: tar.TypeReg},
		"link up":       {Name: "a", Typeflag: tar.TypeSymlink, Linkname: "../../etc"},
		"link absolute": {Name: "a", Typeflag: tar.TypeSymlink, Linkname: "/etc"},
		"hard link":     {Name: "a", Typeflag: tar.TypeLink, Linkname: "b"},
		"device":        {Name: "a", Typeflag: tar.TypeChar},
	} {
		var raw bytes.Buffer
		z := gzip.NewWriter(&raw)
		w := tar.NewWriter(z)
		if err := w.WriteHeader(&h); err != nil {
			t.Fatal(err)
		}
		_, _ = w.Close(), z.Close()
		if err := Unpack(&raw, t.TempDir(), 100); err == nil {
			t.Errorf("%s was unpacked", name)
		}
	}
}

func TestPack_TheSameAgainAndPlainRights(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run"), []byte("x"), 0o4777); err != nil {
		t.Fatal(err)
	}
	var one, two bytes.Buffer
	if _, err := Pack(dir, &one); err != nil {
		t.Fatal(err)
	}
	if _, err := Pack(dir, &two); err != nil || !bytes.Equal(one.Bytes(), two.Bytes()) {
		t.Errorf("not the same: %v", err)
	}
	to := t.TempDir()
	if err := Unpack(&one, to, 100); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(to, "run")); err != nil || info.Mode() != 0o755 {
		t.Errorf("%v %v", info.Mode(), err)
	}
}
