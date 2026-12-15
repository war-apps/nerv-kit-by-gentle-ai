package layered_test

import (
	"encoding/json"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
)

func decode(t *testing.T, r layered.Resolved) map[string]any {
	t.Helper()
	data, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatalf("%v\n%s", err, data)
	}
	return out
}

func TestJSON_RedactsSecretLikeKeys(t *testing.T) {
	r := layered.Resolved{Values: map[string]any{"a": map[string]any{
		"db_password": "x", "api_token": "y", "Client_Secret": "z", "password_env": "DOCKER_PASS", "user": "u",
	}}}
	a := decode(t, r)["values"].(map[string]any)["a"].(map[string]any)
	for _, key := range []string{"db_password", "api_token", "Client_Secret", "password_env"} {
		if a[key] != "<redacted>" {
			t.Errorf("%s = %v, want <redacted>", key, a[key])
		}
	}
	if a["user"] != "u" {
		t.Errorf("user = %v", a["user"])
	}
	if r.Values["a"].(map[string]any)["db_password"] != "x" {
		t.Error("JSON mutated Values")
	}
}

func TestJSON_RedactsInsideLists(t *testing.T) {
	r := layered.Resolved{Values: map[string]any{"targets": []any{map[string]any{"token": "t", "name": "n"}}}}
	item := decode(t, r)["values"].(map[string]any)["targets"].([]any)[0].(map[string]any)
	if item["token"] != "<redacted>" || item["name"] != "n" {
		t.Errorf("item = %v", item)
	}
}

func TestJSON_Shape(t *testing.T) {
	r := layered.Resolved{Values: map[string]any{"a": 1}, Sources: map[string]layered.Layer{"a": layered.Repo}}
	out := decode(t, r)
	if out["sources"].(map[string]any)["a"] != "repo" {
		t.Errorf("sources = %v", out["sources"])
	}
	if _, ok := out["warnings"]; ok {
		t.Error("warnings present without warnings")
	}
	r.Warnings = []string{"w"}
	if got := decode(t, r)["warnings"].([]any); len(got) != 1 {
		t.Errorf("warnings = %v", got)
	}
}

// A mapping or list under a secret-looking key is hidden whole.
func TestJSON_RedactsWholeSubtreesUnderSecretKeys(t *testing.T) {
	r := layered.Resolved{Values: map[string]any{
		"tokens":          []any{"a", "b"},
		"secret":          map[string]any{"value": "x"},
		"ssh_passphrase":  "p",
		"git_credentials": "c",
		"ssh_key":         "~/.ssh/id",
	}}
	v := decode(t, r)["values"].(map[string]any)
	for _, key := range []string{"tokens", "secret", "ssh_passphrase", "git_credentials"} {
		if v[key] != "<redacted>" {
			t.Errorf("%s = %v, want <redacted>", key, v[key])
		}
	}
	if v["ssh_key"] != "~/.ssh/id" {
		t.Errorf("ssh_key = %v (a path, not a secret)", v["ssh_key"])
	}
}
