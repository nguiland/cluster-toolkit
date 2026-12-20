package resource

type MetadataObject struct {
	Metadata Metadata `json:"metadata"`
}

type Metadata struct {
	OwnerReferences []OwnerReference  `json:"ownerReferences"`
	Annotations     map[string]string `json:"annotations"`
}

type OwnerReference struct {
	Kind       Kind
	Name       string
	Controller *bool
}
