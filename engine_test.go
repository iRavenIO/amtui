package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func testZip(t *testing.T) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name string, mode os.FileMode, body string) {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(mode)
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		w.Write([]byte(body))
	}
	add("app/bin/run", 0o755, "#!/bin/sh\n")
	add("app/data.txt", 0o644, "hello")
	add("app/link", os.ModeSymlink|0o777, "bin/run")
	zw.Close()
	return buf.Bytes()
}

func TestUnzipKeepsModesAndSymlinks(t *testing.T) {
	dir := t.TempDir()
	if err := unzip(testZip(t), dir); err != nil {
		t.Fatal(err)
	}
	if fi, err := os.Stat(filepath.Join(dir, "app/bin/run")); err != nil || fi.Mode().Perm()&0o100 == 0 {
		t.Fatalf("executable bit lost: %v %v", fi, err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "app/link")); err != nil || target != "bin/run" {
		t.Fatalf("symlink: %q %v", target, err)
	}
}

func TestUnzipRejectsEscapingPaths(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("../evil")
	w.Write([]byte("x"))
	zw.Close()
	if err := unzip(buf.Bytes(), t.TempDir()); err == nil {
		t.Fatal("a path outside the target was accepted")
	}
}

func TestCRX3Zip(t *testing.T) {
	payload := testZip(t)
	header := []byte("signed header")
	crx := []byte("Cr24")
	crx = binary.LittleEndian.AppendUint32(crx, 3)
	crx = binary.LittleEndian.AppendUint32(crx, uint32(len(header)))
	crx = append(append(crx, header...), payload...)
	got, err := crx3Zip(crx)
	if err != nil || !bytes.Equal(got, payload) {
		t.Fatalf("crx3Zip: %v", err)
	}
	if _, err := crx3Zip([]byte("PK\x03\x04 not a crx")); err == nil {
		t.Fatal("accepted a non-CRX file")
	}
	if _, err := crx3Zip(crx[:20]); err == nil {
		t.Fatal("accepted a truncated CRX")
	}
}

func TestEnginePlatform(t *testing.T) {
	p, err := currentEnginePlatform()
	if err != nil {
		t.Skip(err)
	}
	want := map[string]string{"linux/amd64": "linux64", "linux/arm64": "linux-arm64",
		"darwin/arm64": "mac-arm64", "darwin/amd64": "mac-x64"}[runtime.GOOS+"/"+runtime.GOARCH]
	if p.cft != want {
		t.Fatalf("Chrome for Testing platform %q, want %q", p.cft, want)
	}
}

func TestPruneOld(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"chrome-1", "chrome-2", "other"} {
		os.Mkdir(filepath.Join(dir, d), 0o755)
	}
	pruneOld(dir, "chrome-", "chrome-2")
	for d, want := range map[string]bool{"chrome-1": false, "chrome-2": true, "other": true} {
		if _, err := os.Stat(filepath.Join(dir, d)); (err == nil) != want {
			t.Fatalf("%s present=%v, want %v", d, err == nil, want)
		}
	}
}
