package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"fmt"
	"io"
	"path"
	"strings"
)

// Source references are explicit, independently of the symbols discovered.
// Keep only fixed evidence descriptions, never source text or build flags.
type sourceSurface struct{ kit []string }

func expectedSource(revision string) (sourceSurface, error) {
	for filename, needle := range map[string]string{
		"internal/export/signkey.go": "ed25519.Sign(",
		"internal/export/export.go":  "sha256.New(",
		"internal/api/server.go":     "MinVersion: tls.VersionTLS12",
		"cmd/signalsctl/main.go":     "http.NewRequest(",
	} {
		b, err := execute("git", "show", revision+":"+filename)
		if err != nil || !strings.Contains(b, needle) {
			return sourceSurface{}, fmt.Errorf("expected crypto surface changed in %s", filename)
		}
	}
	manifest, err := execute("git", "show", revision+":deploy/standalone/MANIFEST")
	if err != nil {
		return sourceSurface{}, err
	}
	var result sourceSurface
	for _, name := range strings.Split(manifest, "\n") {
		if name != "" && !strings.HasPrefix(name, "#") {
			result.kit = append(result.kit, name)
		}
	}
	return result, nil
}

type asset struct {
	Name      string `json:"name"`
	Primitive string `json:"primitive"`
	Evidence  string `json:"evidence"`
	Context   string `json:"context"`
	Source    string `json:"source,omitempty"`
}

// Only record implementation families identified by Go definitions.
// The existence of a function does not show a particular mode or usage.
var signatures = []struct{ name, primitive, prefix string }{
	{"TLS", "protocol", "crypto/tls."},
	{"SHA-256", "hash", "crypto/sha256."},
	{"SHA-256", "hash", "crypto/internal/fips140/sha256."},
	{"Ed25519", "signature", "crypto/ed25519."},
	{"Ed25519", "signature", "crypto/internal/fips140/ed25519."},
	{"RSA", "other", "crypto/rsa."},
	{"SHA-512 family", "hash", "crypto/internal/fips140/sha512."},
	{"SHA-1", "hash", "crypto/sha1."},
	{"MD5", "hash", "crypto/md5."},
	{"ECDH", "key-agree", "crypto/ecdh."},
	{"HKDF", "kdf", "crypto/internal/fips140/hkdf."},
	{"PBKDF2", "kdf", "crypto/internal/fips140/pbkdf2."},
	{"HMAC", "mac", "crypto/internal/fips140/hmac."},
	{"ECDSA", "signature", "crypto/ecdsa."},
	{"HMAC", "mac", "crypto/hmac."},
	{"AES", "block-cipher", "crypto/internal/fips140/aes."},
	{"ChaCha20-Poly1305", "ae", "golang.org/x/crypto/chacha20poly1305."},
	{"CSPRNG", "other", "crypto/rand."},
	{"ML-KEM", "kem", "crypto/internal/fips140/mlkem."},
}

func binaryAssets(data []byte, name, goos, arch, version, revision string) ([]asset, error) {
	info, err := buildinfo.Read(bytes.NewReader(data))
	if err != nil || info.Path != "github.com/elevarq/signals/cmd/"+name {
		return nil, fmt.Errorf("missing or different Go command")
	}
	settings := map[string]string{}
	for _, item := range info.Settings {
		settings[item.Key] = item.Value
	}
	flags := " " + settings["-ldflags"] + " "
	const prefix = " github.com/elevarq/signals/internal/safety."
	if (settings["vcs.revision"] != "" && settings["vcs.revision"] != revision) || settings["GOOS"] != goos || settings["GOARCH"] != arch || settings["CGO_ENABLED"] != "0" ||
		!strings.Contains(flags, prefix+"Version="+version+" ") ||
		!(strings.Contains(flags, prefix+"Commit="+revision+" ") || strings.Contains(flags, prefix+"Commit="+revision[:8]+" ")) {
		return nil, fmt.Errorf("binary platform or release metadata mismatch")
	}
	hits := map[string]string{}
	inspect := func(symbol string) {
		symbol = strings.TrimPrefix(symbol, "_")
		if !strings.HasPrefix(symbol, "crypto/") && !strings.HasPrefix(symbol, "golang.org/x/crypto/") {
			return
		}
		for _, sig := range signatures {
			if strings.HasPrefix(symbol, sig.prefix) {
				hits[sig.prefix] = sig.name
			}
		}
	}
	if goos == "linux" {
		file, err := elf.NewFile(bytes.NewReader(data))
		if err != nil || file.Machine != map[string]elf.Machine{"amd64": elf.EM_X86_64, "arm64": elf.EM_AARCH64}[arch] {
			return nil, fmt.Errorf("invalid ELF architecture")
		}
		syms, err := file.Symbols()
		if err != nil {
			return nil, err
		}
		for _, sym := range syms {
			if elf.ST_TYPE(sym.Info) == elf.STT_FUNC && sym.Section != elf.SHN_UNDEF {
				inspect(sym.Name)
			}
		}
	} else {
		file, err := macho.NewFile(bytes.NewReader(data))
		if err != nil || file.Symtab == nil || file.Cpu != map[string]macho.Cpu{"amd64": macho.CpuAmd64, "arm64": macho.CpuArm64}[arch] {
			return nil, fmt.Errorf("invalid Mach-O architecture or symbols")
		}
		for _, sym := range file.Symtab.Syms {
			if sym.Sect > 0 && int(sym.Sect) <= len(file.Sections) && file.Sections[sym.Sect-1].Name == "__text" {
				inspect(sym.Name)
			}
		}
	}
	var out []asset
	sum := hexDigest(data)
	seen := map[string]bool{}
	for _, sig := range signatures {
		if hits[sig.prefix] == "" || seen[sig.name] {
			continue
		}
		seen[sig.name] = true
		a := asset{sig.name, sig.primitive, name + " sha256:" + sum + " defines " + sig.prefix + "*", "linked implementation", ""}
		if name == "signalsctl" && sig.name == "TLS" {
			a.Source = "cmd/signalsctl/main.go"
			a.Context = "HTTP client transport capability"
		}
		if name == "signals" {
			switch sig.name {
			case "Ed25519":
				a.Source = "internal/export/signkey.go"
				a.Context = "export signing"
			case "SHA-256":
				a.Source = "internal/export/export.go"
				a.Context = "export file integrity"
			case "TLS":
				a.Source = "internal/api/server.go"
				a.Context = "optional HTTPS listener with TLS 1.2 minimum"
			}
		}
		out = append(out, a)
	}
	if !seen["TLS"] || !seen["SHA-256"] || (name == "signals" && !seen["Ed25519"]) {
		return nil, fmt.Errorf("required crypto symbols missing")
	}
	return out, nil
}

func shadowsExecutable(header *tar.Header, target string) bool {
	n := path.Clean(header.Name)
	if strings.HasPrefix(target, n+"/") && header.Typeflag != tar.TypeDir {
		return true
	}
	// A whiteout removes that path, or all lower-layer entries in a directory.
	item, whiteout := strings.CutPrefix(path.Base(n), ".wh.")
	if !whiteout {
		return false
	}
	removed := path.Join(path.Dir(n), item)
	if item == ".wh..opq" {
		removed = path.Dir(n)
	}
	return removed == "." || removed == target || strings.HasPrefix(target, removed+"/")
}

// Read only the two expected regular files without extracting a filesystem.
// Reject shadowing, links and removals rather than report a stale lower layer.
func (dir layout) imageAssets(img image, arch, version, revision string) ([]asset, error) {
	bins := map[string][]byte{}
	for _, layer := range img.descriptors {
		f, err := dir.blob(layer, layer.MediaType)
		if err != nil {
			return nil, err
		}
		err = scanTar(f, io.Discard, maxExpandedLayer, func(h *tar.Header, tr io.Reader) error {
			n := path.Clean(h.Name)
			for _, cmd := range []string{"signals", "signalsctl"} {
				target := "usr/local/bin/" + cmd
				if n == target {
					if h.Typeflag != tar.TypeReg || h.Mode&0111 == 0 || h.Size > 256<<20 || bins[cmd] != nil {
						return fmt.Errorf("unexpected executable entry")
					}
					b, err := io.ReadAll(tr)
					if err != nil {
						return err
					}
					bins[cmd] = b
				} else if shadowsExecutable(h, target) {
					return fmt.Errorf("ambiguous image filesystem overlay")
				}
			}
			return nil
		})
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	var result []asset
	for _, cmd := range []string{"signals", "signalsctl"} {
		assets, err := binaryAssets(bins[cmd], cmd, "linux", arch, version, revision)
		if err != nil {
			return nil, fmt.Errorf("image %s/%s: %w", arch, cmd, err)
		}
		result = append(result, assets...)
	}
	return result, nil
}

// The cap covers every expanded byte, including skipped members, headers,
// and tar padding. Read one extra byte to distinguish exhaustion from EOF.
const maxExpandedLayer = 512 << 20

func scanTar(r io.Reader, dst io.Writer, limit int64, visit func(*tar.Header, io.Reader) error) error {
	z, err := gzip.NewReader(r)
	if err != nil {
		return err
	}
	defer z.Close()
	budget := &io.LimitedReader{R: z, N: limit + 1}
	stream := io.TeeReader(budget, dst)
	tr := tar.NewReader(stream)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return err
		}
		if visit != nil {
			if err := visit(h, tr); err != nil {
				return err
			}
		}
	}
	_, err = io.CopyN(io.Discard, stream, budget.N)
	if budget.N == 0 {
		return fmt.Errorf("expanded archive exceeds %d bytes", limit)
	}
	if err != io.EOF {
		return err
	}
	return nil
}
