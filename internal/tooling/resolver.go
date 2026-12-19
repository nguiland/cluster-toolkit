package tooling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/nguiland/cluster-toolkit/internal/logx"
	"github.com/nguiland/cluster-toolkit/internal/toolname"
	"k8s.io/apimachinery/pkg/util/version"
)

type resolver struct {
	cacheDir string
	goos     string
	goarch   string
}

type toolRequirement struct {
	tool            string
	minimumVersion  string
	downloadVersion string
}

func (r resolver) resolve(ctx context.Context, requirement toolRequirement) (string, *version.Version, error) {
	path, err := exec.LookPath(requirement.tool)
	if err == nil {
		v, versionErr := toolVersion(ctx, requirement.tool, path)
		if versionErr == nil && v.AtLeast(version.MustParseSemantic(requirement.minimumVersion)) {
			return path, v, nil
		}
		if err := ctx.Err(); err != nil {
			return "", nil, err
		}
		if versionErr != nil {
			logx.Warn(fmt.Sprintf("Cannot use %s on PATH: %v", requirement.tool, versionErr))
		} else {
			logx.Warn(fmt.Sprintf("%s %s is older than required %s", requirement.tool, v, requirement.minimumVersion))
		}
	} else if !errors.Is(err, exec.ErrNotFound) {
		logx.Warn(fmt.Sprintf("Cannot use %s on PATH: %v", requirement.tool, err))
	}
	return r.cachedOrDownload(ctx, requirement)
}

func (r resolver) cachedOrDownload(ctx context.Context, requirement toolRequirement) (string, *version.Version, error) {
	if r.cacheDir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", nil, fmt.Errorf("Could not find home directory for tool cache: %w", err)
		}
		r.cacheDir = filepath.Join(home, ".cache", "nguiland", "tools")
	}
	path := filepath.Join(r.cacheDir, requirement.tool, requirement.downloadVersion, r.goos+"-"+r.goarch, requirement.tool)
	wantedVersion := version.MustParseSemantic(requirement.downloadVersion)
	v, err := toolVersion(ctx, requirement.tool, path)
	if err == nil && v.AtLeast(version.MustParseSemantic(requirement.minimumVersion)) && v.EqualTo(wantedVersion) {
		return path, v, nil
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	if _, statErr := os.Stat(path); statErr == nil {
		logx.Warn(fmt.Sprintf("Cached %s at %s is invalid; replacing it", requirement.tool, path))
	} else if !errors.Is(statErr, os.ErrNotExist) {
		return "", nil, fmt.Errorf("Could not inspect cached %s at %s: %w", requirement.tool, path, statErr)
	}
	logx.Info(fmt.Sprintf("Downloading %s %s for %s/%s", requirement.tool, requirement.downloadVersion, r.goos, r.goarch))
	if err := r.download(ctx, requirement.tool, requirement.downloadVersion, path); err != nil {
		return "", nil, err
	}
	v, err = toolVersion(ctx, requirement.tool, path)
	if err != nil {
		return "", nil, fmt.Errorf("Could not verify downloaded %s: %w", requirement.tool, err)
	}
	if !v.EqualTo(wantedVersion) {
		return "", nil, fmt.Errorf("Downloaded %s reports version %s; expected %s", requirement.tool, v, requirement.downloadVersion)
	}
	return path, v, nil
}

func toolVersion(ctx context.Context, tool, path string) (*version.Version, error) {
	args := []string{"--version"}
	if tool == toolname.Kubectl {
		args = []string{"version", "--client", "-o", "json"}
	}
	out, err := exec.CommandContext(ctx, path, args...).Output()
	if err != nil {
		return nil, commandError("Could not determine the "+tool+" version", err)
	}
	var raw string
	switch tool {
	case toolname.Kubectl:
		var response clientVersionResponse
		if err := json.Unmarshal(out, &response); err != nil {
			return nil, fmt.Errorf("Could not parse kubectl client version response: %w", err)
		}
		raw = response.ClientVersion.GitVersion
	case toolname.Flux:
		fields := strings.Fields(string(out))
		if len(fields) != 3 || fields[0] != "flux" || fields[1] != "version" {
			return nil, fmt.Errorf("Unexpected flux version output %q; expected \"flux version <version>\"", out)
		}
		raw = fields[2]
	default:
		return nil, fmt.Errorf("Unsupported tool %q", tool)
	}
	v, err := version.ParseSemantic(raw)
	if err != nil {
		return nil, fmt.Errorf("Could not parse %s version %q: %w", tool, raw, err)
	}
	return v, nil
}
