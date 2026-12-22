package v1alpha1

// Group and Version are the API group and version of every declarative kind.
const (
	Group      = "keelgate.evoelsewhere.asia"
	Version    = "v1alpha1"
	APIVersion = Group + "/" + Version
)

// TypeMeta names the kind of a manifest.
type TypeMeta struct {
	APIVersion string `json:"apiVersion,omitempty"`
	Kind       string `json:"kind,omitempty"`
}

// ObjectMeta is the metadata of a manifest. A resource sits in a namespace:
// a tenant's namespace (keelgate-tenant-<tenant> unless the KeelgateTenant
// names another) or the system namespace for platform-wide kinds.
type ObjectMeta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
}

// Condition is one observed fact about a stored item, such as that a provider
// loaded. Services that report status keep them next to the item.
type Condition struct {
	Type               string `json:"type"`
	Status             string `json:"status"`
	ObservedGeneration int64  `json:"observedGeneration,omitempty"`
	Reason             string `json:"reason,omitempty"`
	Message            string `json:"message,omitempty"`
}

// Condition statuses.
const (
	ConditionTrue    = "True"
	ConditionFalse   = "False"
	ConditionUnknown = "Unknown"
)

// FindCondition returns the condition of type typ, or nil.
func FindCondition(conds []Condition, typ string) *Condition {
	for i := range conds {
		if conds[i].Type == typ {
			return &conds[i]
		}
	}
	return nil
}

// SetCondition adds c or replaces the condition of its type.
func SetCondition(conds *[]Condition, c Condition) {
	for i := range *conds {
		if (*conds)[i].Type == c.Type {
			(*conds)[i] = c
			return
		}
	}
	*conds = append(*conds, c)
}

// Kind names, as they appear in a manifest's kind field.
const (
	KindVirtualModel  = "VirtualModel"
	KindEnvironment   = "Environment"
	KindAgent         = "Agent"
	KindTriggerSource = "TriggerSource"
	KindTrigger       = "Trigger"
	KindPolicyRole    = "PolicyRole"
	KindGrader        = "Grader"
	KindSkillBundle   = "SkillBundle"

	KindKeelgateTenant    = "KeelgateTenant"
	KindInferenceProvider = "InferenceProvider"
	KindSandboxImage      = "SandboxImage"
	KindConnection        = "Connection"
	KindMCPServer         = "MCPServer"
	KindOAuthClient       = "OAuthClient"
	KindSkillMarketplace  = "SkillMarketplace"
	KindIntegration       = "Integration"
	// KindSecret is a v1 Secret manifest. It holds the values other manifests
	// name by reference. It is never sent to a service as a resource.
	KindSecret = "Secret"
)

// SystemNamespace is the namespace of platform-wide resources: VirtualModel,
// InferenceProvider, a global MCPServer and a PolicyRole that names its tenant.
const SystemNamespace = "keelgate-system"

// TenantNamespacePrefix prefixes the namespace of a tenant that sets no
// spec.namespace on its KeelgateTenant.
const TenantNamespacePrefix = "keelgate-tenant-"

// RawExtension holds a JSON value the type does not interpret, such as a
// TriggerSource's provider-specific config. Raw is the value as written, and it
// marshals as that value.
type RawExtension struct {
	Raw []byte
}

// MarshalJSON implements json.Marshaler.
func (r RawExtension) MarshalJSON() ([]byte, error) {
	if len(r.Raw) == 0 {
		return []byte("null"), nil
	}
	return r.Raw, nil
}

// UnmarshalJSON implements json.Unmarshaler.
func (r *RawExtension) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		r.Raw = nil
		return nil
	}
	r.Raw = append(r.Raw[:0], b...)
	return nil
}
