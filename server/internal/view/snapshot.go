package view

import (
	"bytes"
	"encoding/json"
	"errors"
)

// ReadOnlySnapshot strips destinations from a validated v2 document, including
// hidden branches and variants the current device may never display. Controls
// become plain labels, so an older renderer cannot turn a local tap into a
// remote action. Bindings remain intact for the native v2 resolver.
func ReadOnlySnapshot(raw json.RawMessage) (json.RawMessage, error) {
	prepared, err := Prepare(raw)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	dec := json.NewDecoder(bytes.NewReader(prepared))
	dec.UseNumber()
	if err := dec.Decode(&doc); err != nil {
		return nil, err
	}
	delete(doc, "onTap")
	data, _ := doc["data"].(map[string]any)
	var strip func(any) error
	strip = func(value any) error {
		node := value.(map[string]any)
		switch node["type"] {
		case "button", "toggle", "link":
			node["type"], node["text"] = "text", node["label"]
			for field := range node {
				switch field {
				case "type", "text", "when", "frame", "padding":
				default:
					delete(node, field)
				}
			}
		case "image":
			source, err := resolveValue(node["source"], data)
			fields, _ := source.(map[string]any)
			if err != nil || fields["kind"] != "asset" {
				return errors.New("script surfaces cannot load remote images")
			}
		}
		children, _ := node["children"].([]any)
		for _, child := range children {
			if err := strip(child); err != nil {
				return err
			}
		}
		return nil
	}
	if err := strip(doc["root"]); err != nil {
		return nil, err
	}
	variants, _ := doc["variants"].(map[string]any)
	for _, root := range variants {
		if err := strip(root); err != nil {
			return nil, err
		}
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(doc); err != nil {
		return nil, err
	}
	return Prepare(bytes.TrimSpace(out.Bytes()))
}
