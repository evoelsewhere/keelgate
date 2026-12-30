package platformsettings

import (
	"encoding/json"
	"fmt"

	"github.com/evoelsewhere/keelgate/backend/internal/platform/config"
)

// The config modules that hold the settings an operator may set.
const (
	brandModule  = "internal/platform/brand"
	eventsModule = "cmd/keelgate-events"
	agentsModule = "cmd/keelgate-agents"
)

// OperatorValues returns the settings the rendered config files set. They win over the console.
func OperatorValues() (Values, error) {
	return operatorValues(config.Overlay)
}

func operatorValues(overlay func(module string) (map[string]any, error)) (Values, error) {
	var v Values
	name, err := lookup(overlay, brandModule, "productName")
	if err != nil {
		return Values{}, err
	}
	if name != nil {
		v.ProductName = fmt.Sprint(name)
	}
	days, err := lookup(overlay, eventsModule, "retention", "defaultDays")
	if err != nil {
		return Values{}, err
	}
	if days != nil {
		if err = convert(days, &v.EventRetentionDays); err != nil {
			return Values{}, fmt.Errorf("%s: retention.defaultDays: %w", eventsModule, err)
		}
	}
	recordDays, err := lookup(overlay, agentsModule, "runRecords", "keptDays")
	if err != nil {
		return Values{}, err
	}
	if recordDays != nil {
		if err = convert(recordDays, &v.RunRecordDays); err != nil {
			return Values{}, fmt.Errorf("%s: runRecords.keptDays: %w", agentsModule, err)
		}
	}
	environments, err := lookup(overlay, agentsModule, "agents", "environments")
	if err != nil {
		return Values{}, err
	}
	if environments != nil {
		// The file may set some dimensions; the others keep their defaults, as they do in keelgate-agents.
		var set struct {
			DefaultSize Size `json:"defaultSize"`
			MaxSize     Size `json:"maxSize"`
		}
		sizes := DefaultSizes()
		set.DefaultSize, set.MaxSize = sizes.Default, sizes.Max
		if err := convert(environments, &set); err != nil {
			return Values{}, fmt.Errorf("%s: agents.environments: %w", agentsModule, err)
		}
		v.EnvironmentSizes = &Sizes{Default: set.DefaultSize, Max: set.MaxSize}
	}
	return v, nil
}

// lookup returns the value at path in the module's rendered file, or nil.
func lookup(overlay func(string) (map[string]any, error), module string, path ...string) (any, error) {
	section, err := overlay(module)
	if err != nil {
		return nil, err
	}
	var value any = section
	for _, key := range path {
		m, ok := value.(map[string]any)
		if !ok {
			return nil, nil
		}
		value = m[key]
	}
	return value, nil
}

func convert(from, to any) error {
	data, err := json.Marshal(from)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, to)
}
