package dockerdesktop

const (
	configContainerdHosts = `server = "https://forgejo.127.0.0.1.nip.io"

[host."https://forgejo.127.0.0.1.nip.io"]
  capabilities = ["pull", "resolve"]
  ca = "/etc/containerd/certs.d/host.docker.internal:443/forgejo-root-ca.crt"
`

	pathContainerdConfig = "/etc/containerd/certs.d/host.docker.internal:443/hosts.toml"
	pathContainerdCert   = "/etc/containerd/certs.d/host.docker.internal:443/forgejo-root-ca.crt"

	rewriteCoreDNS       = "rewrite name exact forgejo.127.0.0.1.nip.io ingress-nginx-controller.local.svc.cluster.local"
	prefixCoreDNSForward = "forward . "
)

const (
	scriptKubelet = `kubelet_defaults=/etc/default/kubelet; if ! grep -q -- '--cloud-provider=external' "$kubelet_defaults"; then if grep -q '^KUBELET_EXTRA_ARGS=' "$kubelet_defaults"; then sed -i '/^KUBELET_EXTRA_ARGS=/ s/$/ --cloud-provider=external/' "$kubelet_defaults"; else printf 'KUBELET_EXTRA_ARGS=--cloud-provider=external\n' >> "$kubelet_defaults"; fi; systemctl daemon-reload; systemctl restart kubelet; fi`

	scriptContainerdRoute = `config_path=/etc/containerd/certs.d/host.docker.internal:443/hosts.toml; expected='server = "https://host.docker.internal:443"'; if [ -f "$config_path" ]; then current=$(cat "$config_path"); if [ "$current" != "$expected" ] && [ "$current" != "$1" ]; then echo "Unexpected existing containerd registry config; refusing overwrite" >&2; exit 1; fi; else mkdir -p "$(dirname "$config_path")"; printf '%s\n' "$expected" > "$config_path"; fi`

	scriptDNSFallback = `awk '$1 == "nameserver" { if (servers != "") servers = servers " "; servers = servers $2 } END { print servers }' /etc/resolv.conf`

	scriptSetDNS = `printf 'nameserver %s\noptions ndots:0\n' "$1" > /etc/resolv.conf`
)
