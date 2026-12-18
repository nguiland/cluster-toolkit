package resource

import (
	"fmt"

	"k8s.io/apimachinery/pkg/types"
)

type Reference struct {
	types.NamespacedName
	Type Type
}

var _ fmt.Stringer = Reference{}

func (r Reference) String() string {
	return r.Namespace + "/" + string(r.Type) + "/" + r.Name
}

func NewReference(namespace, name string, resourceType Type) Reference {
	return Reference{
		NamespacedName: types.NamespacedName{
			Namespace: namespace,
			Name:      name,
		},
		Type: resourceType,
	}
}
