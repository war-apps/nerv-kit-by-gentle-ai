package layered

import (
	"encoding/json"
	"strings"
)

// redacted replaces a secret-looking value in JSON.
const redacted = "<redacted>"

// JSON is r as {"values", "sources", "warnings"} (warnings omitted when
// there are none), indented by two spaces. A value whose key contains
// "password", "token" or "secret" (any case) prints as "<redacted>": the
// output is meant for an agent's transcript.
func (r Resolved) JSON() ([]byte, error) {
	out := struct {
		Values   any              `json:"values"`
		Sources  map[string]Layer `json:"sources"`
		Warnings []string         `json:"warnings,omitempty"`
	}{redact(r.Values, ""), r.Sources, r.Warnings}
	if out.Sources == nil {
		out.Sources = map[string]Layer{}
	}
	return json.MarshalIndent(out, "", "  ")
}

// redact returns a copy of value with secret-looking keys hidden; key is
// the key value sits under.
func redact(value any, key string) any {
	switch v := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(v))
		for k, item := range v {
			out[k] = redact(item, k)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = redact(item, "")
		}
		return out
	default:
		if secretKey(key) {
			return redacted
		}
		return value
	}
}

func secretKey(key string) bool {
	k := strings.ToLower(key)
	return strings.Contains(k, "password") || strings.Contains(k, "token") || strings.Contains(k, "secret")
}
