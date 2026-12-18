package cli

import "fmt"

func usage() error {
	fmt.Println(`Nguiland deployment toolkit

Commands:
  deploy <environment> <namespace>
  setup <cluster> <branch>
  pipeline <namespace> <bootstrap-namespace> <manifest-relative-path> <bootstrap-organization>
  port-forward [--no-detach] [namespace]
  install [host]
  teardown
  reset-kubeadm
  version`)

	return nil
}
