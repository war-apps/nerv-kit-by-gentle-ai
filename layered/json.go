package layered

import (
	"encoding/json"
	"strings"
)

// redacted replaces a secret-looking value in JSON.
const redacted = "<redacted>"

// JSON is r as {"values", "sources", "warnings"} (warnings omitted when
// there are none), indented by two spaces. A value whose key contains
// "password", "passphrase", "token", "secret" or "credential" (any case)
// prints as "<redacted>", a mapping or list under such a key included:
// the output is meant for an agent's transcript.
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
	if secretKey(key) {
		return redacted
	}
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
		return value
	}
}

func secretKey(key string) bool {
	k := strings.ToLower(key)
	for _, word := range []string{"password", "passphrase", "token", "secret", "credential"} {
		if strings.Contains(k, word) {
			return true
		}
	}
	return false
}
