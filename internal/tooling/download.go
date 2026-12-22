package tooling

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/nguiland/cluster-toolkit/internal/toolname"
	"k8s.io/apimachinery/pkg/util/version"
)

const sizeMaxDownload = 256 << 20

var downloadClient = &http.Client{
	Timeout: 5 * time.Minute,
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if req.URL.Scheme != "https" {
			return fmt.Errorf("Refusing non-HTTPS download redirect to %s", req.URL)
		}
		if len(via) >= 10 {
			return fmt.Errorf("Too many download redirects")
		}
		return nil
	},
}

func (r resolver) download(ctx context.Context, tool, release, destination string) error {
	if (r.goos != "linux" && r.goos != "darwin") || (r.goarch != "amd64" && r.goarch != "arm64") {
		return fmt.Errorf("Automatic %s download is unsupported on %s/%s", tool, r.goos, r.goarch)
	}

	var url, checksumURL, archiveName string
	switch tool {
	case toolname.Kubectl:
		url = fmt.Sprintf("https://dl.k8s.io/release/%s/bin/%s/%s/kubectl", release, r.goos, r.goarch)
		checksumURL = url + ".sha256"
	case toolname.Flux:
		releaseVersion := strings.TrimPrefix(release, "v")
		archiveName = fmt.Sprintf("flux_%s_%s_%s.tar.gz", releaseVersion, r.goos, r.goarch)
		base := "https://github.com/fluxcd/flux2/releases/download/" + release + "/"
		url = base + archiveName
		checksumURL = base + "flux_" + releaseVersion + "_checksums.txt"
	default:
		return fmt.Errorf("Unsupported tool %q", tool)
	}

	checksums, err := fetch(ctx, checksumURL, 1<<20)
	if err != nil {
		return fmt.Errorf("Could not download %s checksum: %w", tool, err)
	}
	expected, err := checksumFor(string(checksums), archiveName)
	if err != nil {
		return fmt.Errorf("Could not parse %s checksum: %w", tool, err)
	}
	data, err := fetch(ctx, url, sizeMaxDownload)
	if err != nil {
		return fmt.Errorf("Could not download %s: %w", tool, err)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != expected {
		return fmt.Errorf("Could not download %s: checksum mismatch", tool)
	}

	if tool == toolname.Flux {
		data, err = extractFlux(data)
		if err != nil {
			return fmt.Errorf("Could not extract flux archive: %w", err)
		}
	}
	cacheDir := filepath.Dir(destination)
	if err := os.MkdirAll(cacheDir, 0700); err != nil {
		return fmt.Errorf("Could not create %s cache directory: %w", tool, err)
	}
	f, err := os.CreateTemp(cacheDir, "."+tool+"-*")
	if err != nil {
		return fmt.Errorf("Could not create temporary %s executable: %w", tool, err)
	}
	tempPath := f.Name()
	defer os.Remove(tempPath)
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		return fmt.Errorf("Could not write %s executable: %w", tool, err)
	}
	if err := f.Chmod(0700); err != nil {
		_ = f.Close()
		return fmt.Errorf("Could not make %s executable: %w", tool, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("Could not close %s executable: %w", tool, err)
	}
	actual, err := toolVersion(ctx, tool, tempPath)
	if err != nil {
		return fmt.Errorf("Could not verify downloaded %s: %w", tool, err)
	}
	if !actual.EqualTo(version.MustParseSemantic(release)) {
		return fmt.Errorf("Downloaded %s reports version %s; expected %s", tool, actual, release)
	}
	if err := os.Rename(tempPath, destination); err != nil {
		return fmt.Errorf("Could not install %s executable: %w", tool, err)
	}
	return nil
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := downloadClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("Download request to %s returned %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("Could not download from %s: response exceeds %d bytes", url, limit)
	}
	return data, nil
}

func checksumFor(checksums, filename string) (string, error) {
	for line := range strings.SplitSeq(checksums, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || (filename != "" && (len(fields) != 2 || fields[1] != filename)) {
			continue
		}
		if len(fields[0]) != sha256.Size*2 {
			return "", fmt.Errorf("Invalid SHA-256 checksum")
		}
		if _, err := hex.DecodeString(fields[0]); err != nil {
			return "", fmt.Errorf("Invalid SHA-256 checksum: %w", err)
		}
		return strings.ToLower(fields[0]), nil
	}
	return "", fmt.Errorf("Checksum not found for %q", filename)
}

func extractFlux(data []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer reader.Close()
	tr := tar.NewReader(reader)
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return nil, fmt.Errorf("Flux executable not found in archive")
		}
		if err != nil {
			return nil, err
		}
		if hdr.Name != "flux" && hdr.Name != "./flux" {
			continue
		}
		if hdr.Typeflag != tar.TypeReg || hdr.Size < 0 || hdr.Size > sizeMaxDownload {
			return nil, fmt.Errorf("Invalid flux archive entry")
		}
		return io.ReadAll(tr)
	}
}
