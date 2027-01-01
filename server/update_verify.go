package server

import (
	"encoding/hex"
	"fmt"
	"strings"
)

const (
	// maxUpdateArchiveBytes bounds the downloaded release archive.
	maxUpdateArchiveBytes = 256 << 20
	// maxUpdateBinaryBytes bounds the extracted executable.
	maxUpdateBinaryBytes = 256 << 20
	// maxChecksumFileBytes bounds the checksums.txt download.
	maxChecksumFileBytes = 1 << 20
)

// parseChecksumFor extracts the SHA-256 hex digest for filename from a
// checksums file. It accepts the common "<hex>  <name>" and
// "<hex> *<name>" layouts and ignores unrelated lines.
func parseChecksumFor(content, filename string) (string, error) {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name != filename {
			continue
		}
		digest := strings.ToLower(fields[0])
		if len(digest) != 64 {
			continue
		}
		if _, err := hex.DecodeString(digest); err != nil {
			continue
		}
		return digest, nil
	}
	return "", fmt.Errorf("checksum for %s not found", filename)
}

// normalizeSHA256 validates a "sha256:<hex>" GitHub asset digest.
func normalizeSHA256(digest string) (string, bool) {
	d := strings.ToLower(strings.TrimSpace(digest))
	if !strings.HasPrefix(d, "sha256:") {
		return "", false
	}
	d = strings.TrimPrefix(d, "sha256:")
	if len(d) != 64 {
		return "", false
	}
	if _, err := hex.DecodeString(d); err != nil {
		return "", false
	}
	return d, true
}
