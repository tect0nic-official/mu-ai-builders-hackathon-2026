package gitpr

import (
	"fmt"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// Field-level YAML access: only the dotted path is read or written, every other key survives.

func getField(doc []byte, field string) (string, bool) {
	var m map[string]any
	if err := yaml.Unmarshal(doc, &m); err != nil || m == nil {
		return "", false
	}
	var cur any = m
	for _, p := range strings.Split(field, ".") {
		mm, ok := cur.(map[string]any)
		if !ok {
			return "", false
		}
		if cur, ok = mm[p]; !ok {
			return "", false
		}
	}
	if _, isMap := cur.(map[string]any); isMap {
		return "", false
	}
	return fmt.Sprint(cur), true
}

func setField(doc []byte, field, value string) ([]byte, error) {
	var m map[string]any
	if len(doc) > 0 {
		if err := yaml.Unmarshal(doc, &m); err != nil {
			return nil, err
		}
	}
	if m == nil {
		m = map[string]any{}
	}
	parts := strings.Split(field, ".")
	cur := m
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	last := parts[len(parts)-1]
	if n, err := strconv.ParseInt(value, 10, 64); err == nil {
		cur[last] = n
	} else {
		cur[last] = value
	}
	return yaml.Marshal(m)
}

func yamlUnmarshal(b []byte, v any) error { return yaml.Unmarshal(b, v) }
func yamlMarshal(v any) ([]byte, error)   { return yaml.Marshal(v) }
