package resource

// PostHog adds compiled code and default values to a workflow when it stores it,
// and which defaults it adds depends on each step's template: an email step gets
// a `design`, a `templating` and UTM settings, for example. So what the provider
// stores keeps only the keys the configuration (or the previous state) sets, using
// filterToOnlyIncludeUserFields as the insight and hog function resources do.
// Steps are matched by id, and other lists by position. A changed value under a
// configured key, and a step or list entry added or removed in the PostHog app,
// still show as changes. A key that only the app sets is not tracked.
//
// An import has no configuration to compare with. For it, the functions here
// remove the compiled code and the defaults PostHog is known to add, to keep the
// generated configuration short.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// workflowCompiledKeys are written by PostHog's compiler wherever a workflow holds
// filters or templated values.
var workflowCompiledKeys = []string{"bytecode", "bytecode_error", "bytecode_contract", "transpiled"}

// workflowMaskedSecret is how PostHog returns one entry of a secret dictionary.
const workflowMaskedSecret = "********"

// decodeWorkflowJSON decodes JSON keeping number text, so that integers above
// 2^53 are not rounded.
func decodeWorkflowJSON(raw []byte) (any, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return nil, fmt.Errorf("failed to parse JSON: %w", err)
	}
	return value, nil
}

func asObject(value any) map[string]any {
	object, _ := value.(map[string]any)
	return object
}

func asList(value any) []any {
	list, _ := value.([]any)
	return list
}

// dropDefault removes key from object when it holds the server's default and the
// reference does not set it.
func dropDefault(object, reference map[string]any, key string, isDefault func(any) bool) {
	if _, set := reference[key]; set {
		return
	}
	if value, ok := object[key]; ok && isDefault(value) {
		delete(object, key)
	}
}

func isNull(value any) bool { return value == nil }

func isString(want string) func(any) bool {
	return func(value any) bool { return value == want }
}

func isEmptyList(value any) bool {
	list, ok := value.([]any)
	return ok && len(list) == 0
}

func deleteCompiledKeys(object map[string]any) {
	for _, key := range workflowCompiledKeys {
		delete(object, key)
	}
}

func pruneWorkflowFilters(value, reference any) {
	filters := asObject(value)
	if filters == nil {
		return
	}
	deleteCompiledKeys(filters)
	dropDefault(filters, asObject(reference), "source", isString("events"))
}

// pruneWorkflowFiltersIn prunes the "filters" of each entry of a list.
func pruneWorkflowFiltersIn(value, reference any) {
	references := asList(reference)
	for i, item := range asList(value) {
		var ref map[string]any
		if i < len(references) {
			ref = asObject(references[i])
		}
		pruneWorkflowFilters(asObject(item)["filters"], ref["filters"])
	}
}

// isMaskedSecret reports whether value is PostHog's stand-in for a stored secret.
func isMaskedSecret(value any) bool {
	object := asObject(value)
	if object == nil || object["secret"] != true {
		return false
	}
	switch masked := object["value"].(type) {
	case nil:
		return true
	case string:
		return masked == workflowMaskedSecret
	case map[string]any:
		for _, entry := range masked {
			if entry != workflowMaskedSecret {
				return false
			}
		}
		return true
	default:
		return false
	}
}

// pruneWorkflowInputs handles a step's config.inputs. It never descends into an
// input's value, which is the user's own data.
func pruneWorkflowInputs(value, reference any) {
	inputs := asObject(value)
	references := asObject(reference)
	for key, raw := range inputs {
		ref, configured := references[key]
		if isMaskedSecret(raw) {
			// PostHog never returns a secret. Keep what was configured, and leave
			// out secrets that were set some other way.
			if configured {
				inputs[key] = ref
			} else {
				delete(inputs, key)
			}
			continue
		}
		input := asObject(raw)
		if input == nil {
			continue
		}
		deleteCompiledKeys(input)
		dropDefault(input, asObject(ref), "order", func(any) bool { return true })
		dropDefault(input, asObject(ref), "templating", isString("hog"))
	}
}

func pruneWorkflowAction(action, reference map[string]any) {
	dropDefault(action, reference, "description", isString(""))
	dropDefault(action, reference, "on_error", isNull)
	dropDefault(action, reference, "filters", isNull)
	dropDefault(action, reference, "output_variable", isNull)
	pruneWorkflowFilters(action["filters"], reference["filters"])

	config, ref := asObject(action["config"]), asObject(reference["config"])
	pruneWorkflowFilters(config["filters"], ref["filters"])
	pruneWorkflowFilters(asObject(config["condition"])["filters"], asObject(ref["condition"])["filters"])
	pruneWorkflowFiltersIn(config["events"], ref["events"])
	pruneWorkflowFiltersIn(config["conditions"], ref["conditions"])
	if delay := asObject(config["delay_until"]); delay != nil {
		deleteCompiledKeys(delay)
	}
	pruneWorkflowInputs(config["inputs"], ref["inputs"])
}

// keepConfigured keeps only the keys reference sets. Without a reference, as on
// import, it returns value whole.
func keepConfigured(value, reference any) any {
	if reference == nil {
		return value
	}
	return filterToOnlyIncludeUserFields(reference, value)
}

// pruneWorkflowActions matches steps by id, so reordering them does not pair a
// step with another one's reference. A step the reference does not have, such as
// one added in the PostHog app, only loses the defaults PostHog is known to add,
// so it shows as a change.
func pruneWorkflowActions(value, reference any) any {
	references := map[any]map[string]any{}
	for _, item := range asList(reference) {
		if action := asObject(item); action != nil {
			references[action["id"]] = action
		}
	}
	actions := asList(value)
	for i, item := range actions {
		action := asObject(item)
		if action == nil {
			continue
		}
		ref := references[action["id"]]
		pruneWorkflowAction(action, ref)
		if ref != nil {
			actions[i] = filterToOnlyIncludeUserFields(ref, action)
		}
	}
	return value
}

func pruneWorkflowConversion(value, reference any) any {
	if conversion := asObject(value); conversion != nil {
		ref := asObject(reference)
		deleteCompiledKeys(conversion)
		dropDefault(conversion, ref, "events", isEmptyList)
		pruneWorkflowFiltersIn(conversion["events"], ref["events"])
	}
	return keepConfigured(value, reference)
}

func pruneWorkflowTriggerMasking(value, reference any) any {
	if masking := asObject(value); masking != nil {
		ref := asObject(reference)
		deleteCompiledKeys(masking)
		dropDefault(masking, ref, "threshold", isNull)
		dropDefault(masking, ref, "ttl", isNull)
	}
	return keepConfigured(value, reference)
}

// mergeWorkflowSecrets adds secret inputs, keyed by step id and then input name,
// to the steps of actions.
func mergeWorkflowSecrets(actions any, secrets map[string]map[string]any) error {
	for actionID, inputs := range secrets {
		var config map[string]any
		for _, item := range asList(actions) {
			if action := asObject(item); action["id"] == actionID {
				config = asObject(action["config"])
			}
		}
		if config == nil {
			return fmt.Errorf("actions_json has no step with id %q and a config", actionID)
		}
		merged := asObject(config["inputs"])
		if merged == nil {
			merged = map[string]any{}
			config["inputs"] = merged
		}
		for key, value := range inputs {
			if existing, set := merged[key]; set && !isMaskedSecret(existing) {
				return fmt.Errorf("input %q of step %q is set in both actions_json and sensitive_inputs_wo", key, actionID)
			}
			merged[key] = value
		}
	}
	return nil
}

// parseWorkflowSecrets decodes sensitive_inputs_wo. Errors never include the value.
func parseWorkflowSecrets(raw string) (map[string]map[string]any, error) {
	decoder := json.NewDecoder(strings.NewReader(raw))
	decoder.UseNumber()
	var secrets map[string]map[string]any
	if err := decoder.Decode(&secrets); err != nil {
		return nil, fmt.Errorf(`expected a JSON object shaped {"step_id": {"input_name": {"value": ...}}}`)
	}
	return secrets, nil
}
