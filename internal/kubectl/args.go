package kubectl

type PortForwardArgs struct {
	Host      string
	Port      string
	Service   string
	Target    string
	Namespace string
}
