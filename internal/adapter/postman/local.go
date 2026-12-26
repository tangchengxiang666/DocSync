package postman

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
)

func decodeCollection(raw []byte) (map[string]any, error) {
	var root map[string]any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	if root == nil || len(bytes.TrimSpace(raw[dec.InputOffset():])) != 0 {
		return nil, fmt.Errorf("expected one Postman collection object")
	}
	return root, nil
}

// Collection merges only edit existing leaves and append new items. Walk the
// original item arrays by index so unrelated requests, folder metadata and
// whitespace (including the final newline) survive byte for byte.
func updateLocalJSON(raw []byte, updated map[string]any) ([]byte, error) {
	var out bytes.Buffer
	dec := json.NewDecoder(bytes.NewReader(raw))
	cursor := int64(0)
	write := func(start, end int64, value any) error {
		b, err := json.Marshal(value)
		if err != nil {
			return err
		}
		out.Write(raw[cursor:start])
		out.Write(b)
		cursor = end
		return nil
	}
	var visit func(map[string]any) error
	visit = func(node map[string]any) error {
		if _, err := dec.Token(); err != nil { // {
			return err
		}
		found, hasFields := false, false
		children, _ := node["item"].([]any)
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return err
			}
			hasFields = true
			if key != "item" {
				var skip json.RawMessage
				if err := dec.Decode(&skip); err != nil {
					return err
				}
				continue
			}
			found = true
			tok, err := dec.Token()
			if err != nil {
				return err
			}
			if tok == nil {
				if err := write(dec.InputOffset()-4, dec.InputOffset(), children); err != nil {
					return err
				}
				continue
			}
			if tok != json.Delim('[') {
				return fmt.Errorf("expected an array for Postman item")
			}
			i := 0
			for dec.More() {
				if i >= len(children) {
					return fmt.Errorf("unexpected removal of Postman items")
				}
				child, _ := children[i].(map[string]any)
				i++
				if _, folder := child["item"].([]any); folder {
					if err := visit(child); err != nil {
						return err
					}
					continue
				}
				var original json.RawMessage
				if err := dec.Decode(&original); err != nil {
					return err
				}
				if child == nil {
					continue
				}
				before, err := decodeCollection(original)
				if err != nil {
					return err
				}
				if !reflect.DeepEqual(before, child) {
					end := dec.InputOffset()
					if err := write(end-int64(len(original)), end, child); err != nil {
						return err
					}
				}
			}
			end := dec.InputOffset()
			for ; i < len(children); i++ {
				out.Write(raw[cursor:end])
				cursor = end
				if i > 0 {
					out.WriteByte(',')
				}
				if err := write(end, end, children[i]); err != nil {
					return err
				}
			}
			if _, err := dec.Token(); err != nil { // ]
				return err
			}
		}
		if !found && len(children) > 0 {
			end := dec.InputOffset()
			out.Write(raw[cursor:end])
			cursor = end
			if hasFields {
				out.WriteByte(',')
			}
			out.WriteString(`"item":`)
			if err := write(end, end, children); err != nil {
				return err
			}
		}
		_, err := dec.Token() // }
		return err
	}
	if err := visit(updated); err != nil {
		return nil, err
	}
	out.Write(raw[cursor:])
	if !json.Valid(out.Bytes()) {
		return nil, fmt.Errorf("invalid Postman merge result")
	}
	return out.Bytes(), nil
}
