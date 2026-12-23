package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/resource"
)

func (r Runner) manifest(relativePath string) (string, error) {
	clean := filepath.Clean(relativePath)

	if clean == "." ||
		filepath.IsAbs(clean) ||
		clean == ".." ||
		strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("Invalid %s manifest path: %s", resource.KindPipelineRun.Lower(), relativePath)
	}

	root := r.ManifestRoot

	if root == "" {
		var err error
		root, err = findManifestRoot()
		if err != nil {
			return "", err
		}
	}

	path := filepath.Join(root, clean)

	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf(
			"%s manifest not found: %s (run from the operations repository containing pipelineruns): %w",
			resource.KindPipelineRun,
			path,
			err,
		)
	}

	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s manifest is not a regular file: %s", resource.KindPipelineRun, path)
	}

	return path, nil
}

func findManifestRoot() (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("Unable to get the current working directory: %w", err)
	}

	for dir := cwd; ; dir = filepath.Dir(dir) {
		candidate := filepath.Join(dir, directoryManifest)

		if info, err := os.Stat(candidate); err == nil && info.IsDir() {
			return candidate, nil
		}

		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
	}

	return filepath.Join(cwd, directoryManifest), nil
}
