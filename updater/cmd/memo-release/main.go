// Command memo-release makes a release of a built /usr/lib/memo: archive, manifest and
// signature. It uploads nothing.
package main

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Hale-Linux/memo-package/updater/release"
)

func main() {
	dir := flag.String("memo", "", "the built /usr/lib/memo")
	key := flag.String("key", "", "the private key (ed25519, PEM)")
	url := flag.String("url", "", "the https address of the folder it will be published in")
	out := flag.String("out", "", "the folder to write to")
	arch := flag.String("arch", "", "amd64 or arm64")
	hale := flag.Int("hale", 0, "the oldest Hale it works with")
	flag.Parse()
	if flag.NArg() > 0 || *dir == "" || *key == "" || *url == "" || *out == "" || *arch == "" || *hale == 0 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(*dir, *key, strings.TrimSuffix(*url, "/"), *out, *arch, *hale); err != nil {
		fmt.Fprintln(os.Stderr, "memo-release:", err)
		os.Exit(1)
	}
}

func run(dir, keyFile, url, out, arch string, hale int) error {
	raw, err := os.ReadFile(keyFile)
	if err != nil {
		return err
	}
	key, err := release.PrivateKey(raw)
	if err != nil {
		return fmt.Errorf("%s: %w", keyFile, err)
	}
	m := release.Manifest{Version: release.VersionOf(dir), Arch: arch, Hale: hale}
	if m.Version == "" {
		return errors.New(dir + " has no version")
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		return err
	}
	name := "memo-" + m.Version + "-" + arch + ".tar.gz"
	f, err := os.Create(filepath.Join(out, name))
	if err != nil {
		return err
	}
	sum := sha256.New()
	m.Unpacked, err = release.Pack(dir, io.MultiWriter(f, sum))
	if err == nil {
		m.Size, err = f.Seek(0, io.SeekCurrent)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return err
	}
	m.SHA256, m.URL = hex.EncodeToString(sum.Sum(nil)), url+"/"+name
	manifest, signature, err := release.Seal(key, m)
	if err != nil {
		return err
	}
	base := filepath.Join(out, "memo-"+arch+".json")
	if err := errors.Join(os.WriteFile(base, manifest, 0o644), os.WriteFile(base+".sig", signature, 0o644)); err != nil {
		return err
	}
	fmt.Printf("%s: %d bytes, %s\n", name, m.Size, m.SHA256)
	return nil
}
