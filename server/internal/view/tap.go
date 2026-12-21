package view

import (
	"encoding/json"
	"fmt"
)

// Normalize authoring aliases to the existing View v2 wire primitives. A URL
// always becomes a link and never a server action, including on older clients.
func normalizeTaps(doc map[string]any) (bool, error) {
	changed := false
	var walk func(any, int) error
	walk = func(value any, depth int) error {
		if depth > MaxDepth {
			return fmt.Errorf("view nesting exceeds depth %d", MaxDepth)
		}
		node, ok := value.(map[string]any)
		if !ok {
			return nil
		} // detailed structural errors come from validateNode
		t, _ := node["type"].(string)
		if t == "button" || t == "link" {
			if tap, ok := node["onTap"]; ok {
				attrs, ok := tap.(map[string]any)
				if !ok || len(attrs) == 0 {
					return fmt.Errorf("%s.onTap needs a url or actionId", t)
				}
				for _, key := range []string{"url", "actionId", "params"} {
					if _, exists := node[key]; exists {
						return fmt.Errorf("%s.onTap conflicts with %s", t, key)
					}
				}
				for k, v := range attrs {
					if k != "url" && k != "actionId" && k != "params" {
						return fmt.Errorf("unknown %s.onTap field", t)
					}
					node[k] = v
				}
				delete(node, "onTap")
				changed = true
			}
			_, opens := node["url"]
			_, runs := node["actionId"]
			if opens && runs {
				return fmt.Errorf("%s cannot combine url and actionId", t)
			}
			if opens && t == "button" {
				node["type"] = "link"
				if _, ok := node["style"]; !ok {
					node["style"] = "secondary"
				}
				changed = true
			} else if runs && t == "link" {
				node["type"] = "button"
				if _, ok := node["style"]; !ok {
					node["style"] = "plain"
				}
				changed = true
			}
		}
		if items, ok := node["children"].([]any); ok {
			for _, child := range items {
				if err := walk(child, depth+1); err != nil {
					return err
				}
			}
		}
		return nil
	}
	if err := walk(doc["root"], 0); err != nil {
		return false, err
	}
	if variants, ok := doc["variants"].(map[string]any); ok {
		for _, v := range variants {
			if err := walk(v, 0); err != nil {
				return false, err
			}
		}
	}
	return changed, nil
}

func Validate(raw json.RawMessage) error {
	_, err := Prepare(raw)
	return err
}

// A document-level tap has no appearance. Routes remain distinct so changing
// a destination cannot implicitly enqueue an action as a side effect.
func validateTap(fields, data map[string]any) error {
	if value, ok := fields["url"]; ok && len(fields) == 1 {
		target, err := resolveValue(value, data)
		if err != nil {
			return err
		}
		return checkTapURL("url", target)
	}
	for k := range fields {
		if k != "actionId" && k != "params" {
			return fmt.Errorf("use exactly one of url or actionId")
		}
	}
	action, err := resolveValue(fields["actionId"], data)
	if err != nil {
		return err
	}
	if err = checkActionId("actionId", action); err != nil {
		return err
	}
	if value, ok := fields["params"]; ok {
		m, ok := value.(map[string]any)
		if !ok {
			return fmt.Errorf("params must be an object")
		}
		params, err := resolveValue(m, data)
		if err != nil {
			return err
		}
		return checkParams(params)
	}
	return nil
}
