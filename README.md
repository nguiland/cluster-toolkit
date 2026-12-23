# Nguiland Go deployment toolkit

This is a modular Go deployment toolkit. A distribution archive includes prebuilt executables, `pipelineruns/`, and `on-premises/` resources. Deployers do not need Go when using the archive.

## Quick start

Run commands from the extracted root directory:

```sh
./run.sh version
./run.sh deploy local local
./run.sh setup local main
./run.sh pipeline local platform go-docker/git-event-listener.yaml platform
./run.sh port-forward platform
./run.sh port-forward --no-detach platform
./run.sh install localhost
```

`teardown` and `reset-kubeadm` are destructive operations. `setup` prompts before using the configured SOPS age key.

Leading and trailing whitespace is removed from deployment environment and namespace arguments and setup cluster and branch arguments.

## Forgejo dependency waits

During deployment, the toolkit discovers Forgejo's declared Flux dependencies from the cluster. It starts with the `forgejo-releases` Kustomization until the HelmRelease exists, then uses its Flux ownership labels. It follows Kustomization and HelmRelease `dependsOn`, Flux source references, required `valuesFrom` and `postBuild.substituteFrom`, and supported source and decryption Secret references. Optional references and implicit dependencies inside charts or manifests are not discovered; referenced Secret and ConfigMap contents and keys are not checked.

Missing resources are retried, cycles in the discovered graph abort deployment, and independent resources are waited for concurrently. Custom `dependsOn.readyExpr` expressions are not supported and cause an error. Flux resources must report `Ready=True` for their current generation, except OCI HelmRepositories, which only need to exist. Secrets and ConfigMaps must exist. Discovery and waits share a 15-minute timeout. A Flux object's identity or generation changing during the wait causes an error; retry deployment.

During discovery, the toolkit reports changes to the list of currently missing resources and the current Ready condition of the bootstrap or target-owning Kustomization. Individual readiness waits start once the graph has been discovered.

When the toolkit requests a Flux reconciliation and waits for it, it verifies that Flux has handled that request and that the resource is ready for its current generation.

This is a point-in-time check, not a controller for Flux: Flux can reconcile before or during these waits. Preventing premature reconciliation requires appropriate `dependsOn` and health checks in the Flux configuration itself. Cycles involving resources not yet present cannot be detected until those resources exist.

For bootstrap, the toolkit also finds direct and transitive HelmRelease consumers of Forgejo in the environment and bootstrap namespaces, suspends them, and resumes them in dependency order. Resumption does not wait for each consumer to become ready before resuming the next. The registry provisioner and its discovered consumer prerequisites are resumed at the registry handoff; other consumers are resumed later. Releases already suspended are left suspended; if a required provisioner or its consumer prerequisites were already suspended, deployment reports an error. Restoration errors are also reported. This consumer lookup is a point-in-time snapshot: it does not discover releases in other namespaces or releases created afterwards.

The Flux client can also discover and suspend same-kind Kustomization dependents. The current deployment workflow suspends only HelmRelease dependents.

## Kubernetes resource-wait animation

The same shared monitor is used for Kubernetes resource waits throughout deployment and setup—not only PipelineRuns. It covers waits for resources to exist and for conditions such as `Ready` and `Succeeded`, including Flux resources, workloads, repositories, and Tekton PipelineRuns. Concurrent waits appear together in one task panel.

The deployment publishes all four registry-provisioner and git-event-listener image/chart PipelineRuns concurrently. It then prepares the provisioner, verifies credential handoff, and prepares the listener.

The terminal renderer uses Bubble Tea's alternate screen. It shows application and subprocess logs in a scrollable upper pane and the live Kubernetes resource-wait task panel below it. Spinner frames replace one another in place; terminal resize events recalculate the layout without restarting the animation.

Use the arrow keys or Page Up/Page Down to scroll logs, and End to return to the newest lines. When monitoring ends, the normal terminal screen is restored and the captured log output is replayed there. Set `WAIT_K8S_RESOURCE_ANIMATE=false` to disable the dashboard.

## PipelineRun manifests

PipelineRun manifests are organized by the Tekton Pipeline they reference:

```text
pipelineruns/
├── go-docker/
│   ├── forgejo-registry-provisioner.yaml
│   └── git-event-listener.yaml
└── helm-publish/
    ├── forgejo-registry-provisioner.yaml
    └── git-event-listener.yaml
```

The directory identifies the Tekton Pipeline, while the filename identifies the application being built or published.

The Go CLI discovers the `pipelineruns/` directory by searching the current working directory and its parent directories. You can also configure an explicit manifest root through `Runner.ManifestRoot`.

The supplied PipelineRun manifests set `metadata.namespace` to `${ENVIRONMENT}`. The original Bash `pipelines.sh` waits for completion in the bootstrap namespace. The Go implementation preserves that behavior: it creates the PipelineRun using the environment namespace and waits for it using the bootstrap namespace. Ensure these namespaces are consistent with your deployment configuration.

## Included operational resources

- `pipelineruns/`: Tekton PipelineRun manifests for infrastructure services.
- `on-premises/systemd/port-forward.service`: the systemd unit template used by `install`.
- `on-premises/nginx/nguiland.org`: Nginx virtual-host configuration.
- `on-premises/wireguard/`: WireGuard client/server configuration templates.

The Go CLI uses the PipelineRun manifests and systemd unit. The Nginx and WireGuard files are included as operational configuration assets; the CLI does not automatically install or modify Nginx or WireGuard.

The Nginx template proxies to `10.0.0.2` and ports `9001`–`9005`; the Go port-forward watchdog currently manages only `9001` (Keycloak) and `9002` (Forgejo), matching the supplied Bash script. If the Nginx host reaches the cluster through the supplied WireGuard client address, set `NGUILAND_PORT_FORWARD_HOST=10.0.0.2` (or pass that address to `install`). Ports `9003`–`9005` need a separately managed forwarding path if those upstreams are required.

## Runtime dependencies

The toolkit requires Kubernetes v1.37.0 or newer, kubectl v1.36.1 or newer, and Flux CLI v2.10.2 or newer when running `setup` or `teardown`. It uses compatible tools on `PATH` when available. Otherwise, it downloads official releases, verifies their SHA-256 checksums, and caches them under `~/.cache/nguiland/tools`. If kubectl is outside the supported one-minor-version skew, it downloads the matching server version. Downloading requires network access. The toolkit does not modify the user's `PATH`.

Docker must be installed and configured for Docker Desktop local-cluster operations. Port forwarding additionally uses `lsof`, `pgrep`, and `kill`. The `install` command is for systemd-based Linux and requires `systemctl` and `sudo`. `reset-kubeadm` requires a Linux host with kubeadm v1.37.0 or newer and sudo access. These system dependencies are not installed automatically.

## Build from source

Building requires Go 1.27 or newer. To build a distribution for Linux and macOS on amd64 and arm64:

```sh
make dist
```

The resulting `dist/cluster-toolkit.tar.gz` contains prebuilt executables and the required operational resources. Extract it and run `./run.sh` from its root. In a source checkout without a matching prebuilt executable, `run.sh` builds locally when Go is installed.

GitHub Actions runs `make check` and builds this archive on pushes and pull requests. The archive is available as a workflow artifact.

## Releases

Release Please uses conventional commits on the default branch to maintain a release pull request. A user-facing commit such as `feat:` or `fix:` is needed to open one. Merging that pull request creates a GitHub release and tag, updates the CLI version, and builds and uploads the distribution archive to the release. If the release build or upload fails, rerun the failed job in GitHub Actions.

Repository settings must allow GitHub Actions to create pull requests. Release Please uses the built-in `GITHUB_TOKEN`, so its pull requests do not automatically trigger the build workflow; repositories requiring pull request checks need a separate token or GitHub App configured for Release Please.

The macOS executables are not signed or notarized by Apple, so Gatekeeper may warn when they are opened.

## Configuration

- `NGUILAND_PORT_FORWARD_HOST` (default `localhost`)
- `NGUILAND_ENABLE_PORT_FORWARD` (`true` / `false`; otherwise enabled for `local` and `int`)
- `NGUILAND_BOOTSTRAP_NAMESPACE` (default `platform`)
- `NGUILAND_LOCAL_CLUSTER_PROVIDER` (default `docker-desktop` for `local`)
- `NGUILAND_DOCKER_DESKTOP_NODE` (default `desktop-control-plane`)
- `NGUILAND_PORT_FORWARD_LOG_FILE` (default `port-forward.log`)
- `SOPS_AGE_KEY_FILE`
- `WAIT_K8S_RESOURCE_ANIMATE` (`false` disables Kubernetes resource-wait animation)

### Kubernetes resource-wait animation

Kubernetes resource-wait progress is rendered in the terminal's alternate screen buffer.

The upper pane shows captured application and subprocess logs; the lower pane shows the live resource-wait task states and spinner. Use ↑/↓ or Page Up/Page Down to scroll the log pane and End to follow the latest output. Bubble Tea handles terminal resize events and redraws the frame in place. On exit, the previous terminal screen is restored and all captured output is replayed to the normal terminal.

When stdout is not an interactive terminal (for example, when output is captured by an IDE, CI job, or redirected to a file), animation is disabled automatically. In that mode, the monitor prints one status line per task event instead of emitting repeated spinner frames. Set `WAIT_K8S_RESOURCE_ANIMATE=false` to disable monitor output entirely.

On Apple Silicon (M-series), the distribution uses the native `darwin/arm64` executable.
