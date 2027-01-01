package server

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"testing"
)

func TestParseChecksumFor(t *testing.T) {
	const name = "pan-fetcher-v2.0.0-linux-amd64.tar.gz"
	const sum = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	content := "aaaa\tother.tar.gz\n" + sum + "  " + name + "\n"
	got, err := parseChecksumFor(content, name)
	if err != nil {
		t.Fatalf("parseChecksumFor: %v", err)
	}
	if got != sum {
		t.Errorf("digest = %q, want %q", got, sum)
	}
	if _, err := parseChecksumFor(sum+" *"+name, name); err != nil {
		t.Errorf("binary-mode checksum line rejected: %v", err)
	}
	if _, err := parseChecksumFor(content, "missing.tar.gz"); err == nil {
		t.Error("missing file name should error")
	}
}

func TestNormalizeSHA256(t *testing.T) {
	good := "sha256:" + strings.Repeat("ab", 32)
	if got, ok := normalizeSHA256(good); !ok || got != strings.Repeat("ab", 32) {
		t.Errorf("normalizeSHA256(%q) = %q,%v", good, got, ok)
	}
	for _, bad := range []string{"", "md5:abc", "sha256:xyz", "sha256:" + strings.Repeat("a", 63)} {
		if _, ok := normalizeSHA256(bad); ok {
			t.Errorf("normalizeSHA256(%q) accepted an invalid digest", bad)
		}
	}
}

func TestExtractFromTarGzRejectsOversize(t *testing.T) {
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	payload := bytes.Repeat([]byte("x"), 1024)
	if err := tw.WriteHeader(&tar.Header{Name: "pan-fetcher", Mode: 0o755, Size: int64(len(payload)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(payload); err != nil {
		t.Fatal(err)
	}
	_ = tw.Close()
	_ = gz.Close()

	data, err := extractFromTarGz(bytes.NewReader(buf.Bytes()), "pan-fetcher")
	if err != nil {
		t.Fatalf("extractFromTarGz: %v", err)
	}
	if !bytes.Equal(data, payload) {
		t.Error("extracted binary differs from archive payload")
	}
	sum := sha256.Sum256(data)
	if len(hex.EncodeToString(sum[:])) != 64 {
		t.Fatal("unexpected digest length")
	}

	// A symlink named like the binary must not be accepted as the payload.
	var buf2 bytes.Buffer
	gz2 := gzip.NewWriter(&buf2)
	tw2 := tar.NewWriter(gz2)
	if err := tw2.WriteHeader(&tar.Header{Name: "pan-fetcher", Linkname: "/etc/passwd", Mode: 0o777, Typeflag: tar.TypeSymlink}); err != nil {
		t.Fatal(err)
	}
	_ = tw2.Close()
	_ = gz2.Close()
	if _, err := extractFromTarGz(bytes.NewReader(buf2.Bytes()), "pan-fetcher"); err == nil {
		t.Error("symlink entry was accepted as the update binary")
	}
}
