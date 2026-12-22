package v1alpha1

// ApplyDefaults fills the unset fields of a spec that have a default. It works
// on the generic form of the spec, before it is decoded into the
// kind's type, because a Go zero value cannot tell an unset boolean from false.
// A kind with no defaults is left unchanged.
func ApplyDefaults(kind string, spec map[string]any) {
	if spec == nil {
		return
	}
	switch kind {
	case KindVirtualModel:
		setDefault(spec, "strategy", "priority")
		setDefault(spec, "enabled", true)
		for _, r := range maps(spec["routes"]) {
			setDefault(r, "priority", float64(1))
			setDefault(r, "enabled", true)
		}
	case KindAgent:
		setDefault(spec, "framework", "claude-code")
		setDefault(spec, "identityMode", "autonomous")
		setNestedDefault(spec, "connectivity", "mode", "none")
		setNestedDefault(spec, "budget", "resetCadence", "monthly")
	case KindTriggerSource:
		setDefault(spec, "enabled", true)
	case KindTrigger:
		setDefault(spec, "kind", "webhook")
		setDefault(spec, "enabled", true)
		setNestedDefault(spec, "schedule", "timezone", "UTC")
	case KindPolicyRole:
		setNestedDefault(spec, "budget", "resetCadence", "monthly")
	case KindGrader:
		setDefault(spec, "threshold", map[string]any{"pass": 0.7, "fail": 0.3})
	case KindKeelgateTenant:
		setDefault(spec, "active", true)
		setDefault(spec, "apiAuthoring", "Enabled")
		setNestedDefault(spec, "budget", "resetCadence", "monthly")
		setNestedDefault(spec, "oidc", "scopes", []any{"openid", "profile", "email"})
	}
}

func setDefault(m map[string]any, key string, v any) {
	if _, ok := m[key]; !ok {
		m[key] = v
	}
}

// setNestedDefault sets a default in the block of the spec, when the spec has that block.
func setNestedDefault(spec map[string]any, block, key string, v any) {
	if b, ok := spec[block].(map[string]any); ok {
		setDefault(b, key, v)
	}
}

// maps returns the elements of a decoded list that are objects.
func maps(v any) []map[string]any {
	list, _ := v.([]any)
	var out []map[string]any
	for _, e := range list {
		if m, ok := e.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
