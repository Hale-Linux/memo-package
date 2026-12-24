package release

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Pack writes the folder dir as an archive and returns the size of its files. The
// same folder always gives the same archive.
func Pack(dir string, w io.Writer) (size int64, err error) {
	z, err := gzip.NewWriterLevel(w, gzip.BestCompression)
	if err != nil {
		return 0, err
	}
	t := tar.NewWriter(z)
	err = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == dir {
			return err
		}
		name, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		h := &tar.Header{Name: filepath.ToSlash(name), Mode: 0o644, Format: tar.FormatPAX}
		switch {
		case d.IsDir():
			h.Typeflag, h.Mode = tar.TypeDir, 0o755
			return t.WriteHeader(h)
		case info.Mode()&fs.ModeSymlink != 0:
			h.Typeflag = tar.TypeSymlink
			if h.Linkname, err = os.Readlink(p); err != nil {
				return err
			}
			return t.WriteHeader(h)
		case !info.Mode().IsRegular():
			return fmt.Errorf("%s is not a file", p)
		}
		h.Typeflag, h.Size = tar.TypeReg, info.Size()
		if info.Mode()&0o111 != 0 {
			h.Mode = 0o755
		}
		if err := t.WriteHeader(h); err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		size += h.Size
		_, err = io.Copy(t, f)
		return err
	})
	return size, errors.Join(err, t.Close(), z.Close())
}

var errArchive = errors.New("the archive holds something that does not belong there")

// Unpack writes the archive into the empty folder dir. Only files, folders and links
// that stay inside come out, with plain rights, and never more than limit bytes.
func Unpack(r io.Reader, dir string, limit int64) error {
	root, err := os.OpenRoot(dir) // no name in the archive leads out of it
	if err != nil {
		return err
	}
	defer root.Close()
	z, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	for t := tar.NewReader(z); ; {
		h, err := t.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		name := path.Clean(h.Name)
		if !filepath.IsLocal(name) {
			return fmt.Errorf("%w: %q", errArchive, h.Name)
		}
		if name == "." {
			continue
		}
		switch h.Typeflag {
		case tar.TypeDir:
			err = root.MkdirAll(name, 0o755)
		case tar.TypeSymlink:
			if path.IsAbs(h.Linkname) || !filepath.IsLocal(path.Join(path.Dir(name), h.Linkname)) {
				return fmt.Errorf("%w: a link to %q", errArchive, h.Linkname)
			}
			err = root.Symlink(h.Linkname, name)
		case tar.TypeReg:
			if limit -= h.Size; h.Size < 0 || limit < 0 {
				return fmt.Errorf("%w: more than the manifest says", errArchive)
			}
			err = unpackFile(root, name, h.Mode&0o111 != 0, t)
		default:
			return fmt.Errorf("%w: %q", errArchive, h.Name)
		}
		if err != nil {
			return err
		}
	}
}

func unpackFile(root *os.Root, name string, program bool, r io.Reader) error {
	if dir := path.Dir(name); dir != "." {
		if err := root.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	mode := os.FileMode(0o644)
	if program {
		mode = 0o755
	}
	f, err := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(f, r)
	return errors.Join(err, f.Chmod(mode), f.Sync(), f.Close())
}

// VersionFile is the name of the version file inside /usr/lib/memo.
const VersionFile = "version"

// VersionOf reads the version of a Memo folder, "" when it has none.
func VersionOf(dir string) string {
	raw, err := os.ReadFile(filepath.Join(dir, VersionFile))
	if v := strings.TrimSpace(string(raw)); err == nil && ValidVersion(v) {
		return v
	}
	return ""
}
