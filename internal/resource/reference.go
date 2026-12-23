package resource

import (
	"fmt"

	"k8s.io/apimachinery/pkg/types"
)

type Reference struct {
	types.NamespacedName
	Kind Kind
}

var _ fmt.Stringer = Reference{}

func (r Reference) String() string {
	return r.Namespace + "/" + r.Kind.Lower() + "/" + r.Name
}

func NewReference(namespace, name string, kind Kind) Reference {
	return Reference{
		Namespace: namespace,
		Name:      name,
		Kind:      kind,
	}
}
