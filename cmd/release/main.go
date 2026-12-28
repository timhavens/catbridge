// release builds CAT Bridge for each system and packs it into dist, with the checksums.
// Run it in the repository's folder: go run ./cmd/release
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

var targets = []struct{ system, arch, name string }{
	{"windows", "amd64", "windows"},
	{"linux", "amd64", "linux-x64"},
	{"linux", "arm64", "linux-arm64"},
	{"darwin", "arm64", "mac-apple-silicon"},
	{"darwin", "amd64", "mac-intel"},
}

type file struct {
	name string
	mode int64
	data []byte
}

func output(name string, args ...string) (string, error) {
	c := exec.Command(name, args...)
	c.Stderr = os.Stderr
	b, err := c.Output()
	return strings.TrimSpace(string(b)), err
}

func run() error {
	version := flag.String("version", "test", "for the files' names, such as v0.1.0")
	out := flag.String("o", "dist", "where the files go")
	flag.Parse()
	if changed, err := output("git", "status", "--porcelain"); err != nil || changed != "" {
		return fmt.Errorf("commit the changes first, so that the version tells what is in it: %s %v", changed, err)
	}
	if err := os.MkdirAll(*out, 0o755); err != nil {
		return err
	}
	root, err := output("go", "env", "GOROOT")
	if err != nil {
		return err
	}
	var with []file
	for _, f := range [][2]string{{"HELP.pdf", "HELP.pdf"}, {"README.md", "README.md"}, {"LICENSE", "LICENSE.txt"}, {filepath.Join(root, "LICENSE"), "LICENSE-Go.txt"}} { // Go's own parts are in the program
		b, err := os.ReadFile(f[0])
		if err != nil {
			return err
		}
		with = append(with, file{f[1], 0o644, b})
	}
	var sums strings.Builder
	for _, t := range targets {
		var all []file
		for _, program := range []string{"catbridge", "catbridge-probe"} {
			name, flags := program, "-s -w"
			if t.system == "windows" {
				if name += ".exe"; program == "catbridge" {
					flags += " -H=windowsgui" // the probe is for a terminal
				}
			}
			built := filepath.Join(*out, "building")
			c := exec.Command("go", "build", "-trimpath", "-ldflags", flags, "-o", built, "./cmd/"+program)
			c.Env = append(os.Environ(), "GOOS="+t.system, "GOARCH="+t.arch, "CGO_ENABLED=0")
			c.Stderr = os.Stderr
			if err := c.Run(); err != nil {
				return fmt.Errorf("%s: %w", t.name, err)
			}
			b, err := os.ReadFile(built)
			if err != nil {
				return err
			}
			os.Remove(built)
			all = append(all, file{name, 0o755, b})
		}
		name, pack := "catbridge-"+*version+"-"+t.name, tarred
		if t.system == "windows" {
			name, pack = name+".zip", zipped
		} else {
			name += ".tar.gz"
		}
		b, err := pack(append(all, with...))
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(*out, name), b, 0o644); err != nil {
			return err
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(b), name)
	}
	fmt.Print(sums.String())
	return os.WriteFile(filepath.Join(*out, "SHA256SUMS.txt"), []byte(sums.String()), 0o644)
}

func zipped(all []file) ([]byte, error) {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for _, f := range all {
		w, err := z.CreateHeader(&zip.FileHeader{Name: "catbridge/" + f.name, Method: zip.Deflate, Modified: time.Now()})
		if err == nil {
			_, err = w.Write(f.data)
		}
		if err != nil {
			return nil, err
		}
	}
	err := z.Close()
	return b.Bytes(), err
}

func tarred(all []file) ([]byte, error) {
	var b bytes.Buffer
	g := gzip.NewWriter(&b)
	t := tar.NewWriter(g)
	for _, f := range all {
		err := t.WriteHeader(&tar.Header{Name: "catbridge/" + f.name, Mode: f.mode, Size: int64(len(f.data)), ModTime: time.Now()})
		if err == nil {
			_, err = io.Copy(t, bytes.NewReader(f.data))
		}
		if err != nil {
			return nil, err
		}
	}
	if err := t.Close(); err != nil {
		return nil, err
	}
	err := g.Close()
	return b.Bytes(), err
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
