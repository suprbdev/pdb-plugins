// Command build compiles the plugins of this repository into dist: for each
// one a directory that pdbq and pdbr load, the same as a .tar.gz, and a line in
// checksums.txt for the archive and for its plugin.yaml, whose hash the
// configuration of a server needs.
//
// The result depends on the source and the Go version only, so anyone can
// build a release again and compare.
package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/suprbdev/pdbcore/plugin/loader"
)

const hashPlaceholder = "MODULE_SHA256"

func main() {
	version := flag.String("version", "", "fail unless every plugin has this version (a leading v is ignored)")
	flag.Parse()
	if err := run(strings.TrimPrefix(*version, "v")); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(version string) error {
	manifests, err := filepath.Glob("*/plugin.yaml")
	if err != nil {
		return err
	}
	if len(manifests) == 0 {
		return fmt.Errorf("no plugins here: run it from the root of the repository")
	}
	if err := os.RemoveAll("dist"); err != nil {
		return err
	}
	var sums strings.Builder
	for _, m := range manifests {
		lines, err := build(filepath.Dir(m), version)
		if err != nil {
			return fmt.Errorf("%s: %w", filepath.Dir(m), err)
		}
		sums.WriteString(lines)
	}
	fmt.Print(sums.String())
	return os.WriteFile("dist/checksums.txt", []byte(sums.String()), 0o644)
}

// build compiles the plugin in the directory name, checks it as a server
// would, and returns its lines of checksums.txt.
func build(name, version string) (string, error) {
	out := filepath.Join("dist", name)
	if err := os.MkdirAll(out, 0o755); err != nil {
		return "", err
	}
	module := filepath.Join(out, "plugin.wasm")
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags=-s -w", "-buildmode=c-shared", "-o", module, "./"+name)
	cmd.Env = append(os.Environ(), "GOOS=wasip1", "GOARCH=wasm", "CGO_ENABLED=0")
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		return "", err
	}
	code, err := os.ReadFile(module)
	if err != nil {
		return "", err
	}
	manifest, err := os.ReadFile(filepath.Join(name, "plugin.yaml"))
	if err != nil {
		return "", err
	}
	if bytes.Count(manifest, []byte(hashPlaceholder)) != 1 {
		return "", fmt.Errorf("plugin.yaml does not have %s once", hashPlaceholder)
	}
	manifest = bytes.Replace(manifest, []byte(hashPlaceholder), []byte(hash(code)), 1)
	if err := os.WriteFile(filepath.Join(out, "plugin.yaml"), manifest, 0o644); err != nil {
		return "", err
	}
	var about bytes.Buffer
	if err := loader.Inspect(&about, out); err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(about.String(), ",")
	if got, ok := strings.CutPrefix(first, name+" "); !ok || (version != "" && got != version) {
		return "", fmt.Errorf("plugin.yaml is of %s, want %s %s", first, name, version)
	}
	archive, err := pack(name, map[string][]byte{"plugin.yaml": manifest, "plugin.wasm": code})
	if err != nil {
		return "", err
	}
	file := name + ".tar.gz"
	if err := os.WriteFile(filepath.Join("dist", file), archive, 0o644); err != nil {
		return "", err
	}
	return fmt.Sprintf("%s  %s\n%s  %s/plugin.yaml\n", hash(archive), file, hash(manifest), name), nil
}

// pack returns a .tar.gz of files in the directory dir. It holds no times or
// owners, so the same files always give the same archive.
func pack(dir string, files map[string][]byte) ([]byte, error) {
	var out bytes.Buffer
	zw := gzip.NewWriter(&out)
	tw := tar.NewWriter(zw)
	for _, name := range []string{"plugin.yaml", "plugin.wasm"} {
		h := &tar.Header{Name: dir + "/" + name, Mode: 0o644, Size: int64(len(files[name])), ModTime: time.Unix(0, 0), Format: tar.FormatUSTAR}
		if err := tw.WriteHeader(h); err != nil {
			return nil, err
		}
		if _, err := io.Copy(tw, bytes.NewReader(files[name])); err != nil {
			return nil, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func hash(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
