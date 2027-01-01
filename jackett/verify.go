package jackett

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
)

const (
	// maxArchiveBytes bounds a downloaded release archive.
	maxArchiveBytes = 512 << 20
	// maxExtractedBytes bounds the total decompressed output.
	maxExtractedBytes = 1 << 30
	// maxFileBytes bounds one extracted file.
	maxFileBytes = 256 << 20
)

// verifyFileSHA256 checks a downloaded file against an expected hex digest.
func verifyFileSHA256(path, wantHex string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return err
	}
	got := hex.EncodeToString(h.Sum(nil))
	if !strings.EqualFold(got, strings.TrimSpace(wantHex)) {
		return fmt.Errorf("SHA-256 mismatch: got %s, want %s", got, wantHex)
	}
	return nil
}

// fetchSHAFromChecksums downloads a checksums file and returns the digest
// listed for filename. Lines may be "<hex>  <name>" or "<name>  <hex>".
func fetchSHAFromChecksums(ctx context.Context, client *http.Client, url, filename string) (string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "pan-fetcher")
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checksums HTTP %d", resp.StatusCode)
	}
	data, err := readLimited(resp.Body, 1<<20)
	if err != nil {
		return "", err
	}
	return parseChecksumFile(string(data), filename)
}

func parseChecksumFile(content, filename string) (string, error) {
	for _, line := range strings.Split(content, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 2 {
			continue
		}
		candidate := strings.TrimPrefix(fields[1], "*")
		if candidate != filename {
			continue
		}
		hexPart := fields[0]
		if len(hexPart) != 64 {
			continue
		}
		if _, err := hex.DecodeString(hexPart); err != nil {
			continue
		}
		return strings.ToLower(hexPart), nil
	}
	return "", fmt.Errorf("checksum for %s not found", filename)
}
