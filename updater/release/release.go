// Package release is what a published Memo looks like: an archive of /usr/lib/memo, a
// small manifest that describes it and a signature of the manifest.
package release

import (
	"bytes"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// Manifest is the file that `--source` names. Beside it lies the signature, with
// ".sig" at the end of the name.
type Manifest struct {
	Version  string `json:"version"`
	Arch     string `json:"arch"`     // as Go calls it: amd64, arm64
	URL      string `json:"url"`      // of the archive, https
	SHA256   string `json:"sha256"`   // of the archive
	Size     int64  `json:"size"`     // of the archive
	Unpacked int64  `json:"unpacked"` // of its files
	Hale     int    `json:"hale"`     // the oldest Hale it works with
}

const (
	// MaxManifest bounds what is read before the signature is known to be good.
	MaxManifest  = 64 << 10
	maxArchive   = 2 << 30
	maxUnpacked  = 4 << 30
	signatureTag = "hale memo manifest 1\n" // so that no other signed text passes for one
)

var versionRe = regexp.MustCompile(`^[0-9]{1,14}(\.[0-9]{1,14}){1,5}$`)

// ValidVersion reports whether v can be compared, and be the name of a folder.
func ValidVersion(v string) bool { return versionRe.MatchString(v) }

// Compare orders two valid versions, number by number.
func Compare(a, b string) int {
	x, y := numbers(a), numbers(b)
	for len(x) < len(y) {
		x = append(x, 0)
	}
	for len(y) < len(x) {
		y = append(y, 0)
	}
	return slices.Compare(x, y)
}

func numbers(v string) []uint64 {
	var out []uint64
	for part := range strings.SplitSeq(v, ".") {
		n, _ := strconv.ParseUint(part, 10, 64)
		out = append(out, n)
	}
	return out
}

// ErrSignature means that the owner's key did not sign this.
var ErrSignature = errors.New("the signature is not good")

// Open checks the signature and reads the manifest. Nothing of an unsigned one is used.
func Open(key ed25519.PublicKey, manifest, signature []byte) (Manifest, error) {
	var m Manifest
	sig, err := base64.StdEncoding.DecodeString(string(bytes.TrimSpace(signature)))
	if err != nil || len(key) != ed25519.PublicKeySize || !ed25519.Verify(key, tagged(manifest), sig) {
		return m, ErrSignature
	}
	if err := json.Unmarshal(manifest, &m); err != nil {
		return m, fmt.Errorf("the manifest: %w", err)
	}
	return m, m.check()
}

// Seal writes the manifest and its signature.
func Seal(key ed25519.PrivateKey, m Manifest) (manifest, signature []byte, err error) {
	if err := m.check(); err != nil {
		return nil, nil, err
	}
	manifest, err = json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	manifest = append(manifest, '\n')
	signature = []byte(base64.StdEncoding.EncodeToString(ed25519.Sign(key, tagged(manifest))) + "\n")
	return manifest, signature, nil
}

func tagged(manifest []byte) []byte { return append([]byte(signatureTag), manifest...) }

func (m Manifest) check() error {
	sum, err := hex.DecodeString(m.SHA256)
	switch {
	case !ValidVersion(m.Version):
		return fmt.Errorf("the manifest: %q is no version", m.Version)
	case err != nil || len(sum) != 32:
		return errors.New("the manifest: no checksum")
	case !strings.HasPrefix(m.URL, "https://"):
		return errors.New("the manifest: the archive is not at an https address")
	case m.Size <= 0 || m.Size > maxArchive || m.Unpacked <= 0 || m.Unpacked > maxUnpacked:
		return errors.New("the manifest: an impossible size")
	case m.Hale <= 0 || m.Arch == "":
		return errors.New("the manifest: it does not say what it works with")
	}
	return nil
}

// PublicKey reads what `openssl pkey -pubout` writes.
func PublicKey(raw []byte) (ed25519.PublicKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("not a public key in PEM form")
	}
	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	if ed, ok := key.(ed25519.PublicKey); ok {
		return ed, nil
	}
	return nil, errors.New("not an ed25519 key")
}

// PrivateKey reads what `openssl genpkey -algorithm ed25519` writes.
func PrivateKey(raw []byte) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode(raw)
	if block == nil {
		return nil, errors.New("not a key in PEM form")
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, err
	}
	if ed, ok := key.(ed25519.PrivateKey); ok {
		return ed, nil
	}
	return nil, errors.New("not an ed25519 key")
}
