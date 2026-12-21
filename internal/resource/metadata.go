package resource

type MetadataObject struct {
	Metadata Metadata `json:"metadata"`
}

type Metadata struct {
	Name            string            `json:"name"`
	Namespace       string            `json:"namespace"`
	UID             string            `json:"uid"`
	ResourceVersion string            `json:"resourceVersion"`
	Generation      int64             `json:"generation"`
	Labels          map[string]string `json:"labels"`
	OwnerReferences []OwnerReference  `json:"ownerReferences"`
	Annotations     map[string]string `json:"annotations"`
}

type OwnerReference struct {
	Kind       Kind
	Name       string
	Controller *bool
}
