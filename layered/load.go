package layered

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"

	"gopkg.in/yaml.v3"
)

// Load reads p's three layers (a missing or empty file is an empty layer)
// and merges them under r.
func Load(p Paths, r Rules) (Resolved, error) {
	res := Resolved{Values: map[string]any{}, Sources: map[string]Layer{}}
	for _, layer := range []struct {
		name Layer
		path string
	}{{Global, p.Global}, {Repo, p.Repo}, {Local, p.Local}} {
		if layer.path == "" {
			continue
		}
		values, err := readLayer(layer.path)
		if err != nil {
			return Resolved{}, err
		}
		if layer.name == Repo {
			seen := map[string]bool{}
			values = filter(values, "", r.personal, func(path string) {
				if !seen[path] {
					seen[path] = true
					res.Warnings = append(res.Warnings, fmt.Sprintf(
						"%s is personal and is ignored in %s: move it to .ai-workflow/%s.local.yaml or your global %s.yaml (nerv migrate offers this)",
						path, layer.path, p.Tool, p.Tool))
				}
			})
		} else {
			values = filter(values, "", r.repoOnly, func(string) {})
		}
		merge(res.Values, values, "", layer.name, res.Sources)
	}
	sort.Strings(res.Warnings)
	return res, nil
}

// readLayer decodes path as a mapping.
func readLayer(path string) (map[string]any, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var node any
	if err := yaml.Unmarshal(data, &node); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if node == nil {
		return nil, nil
	}
	values, ok := node.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("%s: the top level is not a mapping", path)
	}
	if err := checkKeys(values, ""); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return values, nil
}

// checkKeys refuses a mapping with a non-string key anywhere in value:
// yaml.v3 decodes one as map[any]any, which the key filters would not
// look inside, so a personal key beside it would slip through.
func checkKeys(value any, path string) error {
	switch v := value.(type) {
	case map[string]any:
		for key, item := range v {
			if err := checkKeys(item, join(path, key)); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range v {
			if err := checkKeys(item, path+"[]"); err != nil {
				return err
			}
		}
	case map[any]any:
		return fmt.Errorf("a key under %q is not a string", path)
	}
	return nil
}

// join appends key to the dotted path prefix.
func join(prefix, key string) string {
	if prefix == "" {
		return key
	}
	return prefix + "." + key
}

// filter returns a copy of values without the keys drop matches, calling
// dropped for each removed path.
func filter(values map[string]any, prefix string, drop func(string) bool, dropped func(string)) map[string]any {
	out := make(map[string]any, len(values))
	for key, value := range values {
		path := join(prefix, key)
		if drop(path) {
			dropped(path)
			continue
		}
		out[key] = filterValue(value, path, drop, dropped)
	}
	return out
}

func filterValue(value any, path string, drop func(string) bool, dropped func(string)) any {
	switch v := value.(type) {
	case map[string]any:
		return filter(v, path, drop, dropped)
	case []any:
		items := make([]any, len(v))
		for i, item := range v {
			items[i] = filterValue(item, path+"[]", drop, dropped)
		}
		return items
	default:
		return value
	}
}

// merge lays src over dst: mappings key by key, anything else whole,
// recording the leaves' layer in sources.
func merge(dst, src map[string]any, prefix string, layer Layer, sources map[string]Layer) {
	for key, value := range src {
		path := join(prefix, key)
		srcMap, srcIsMap := value.(map[string]any)
		dstMap, dstIsMap := dst[key].(map[string]any)
		switch {
		case srcIsMap && dstIsMap:
			merge(dstMap, srcMap, path, layer, sources)
		case srcIsMap:
			clearSources(sources, path)
			fresh := map[string]any{}
			merge(fresh, srcMap, path, layer, sources)
			dst[key] = fresh
		default:
			clearSources(sources, path)
			dst[key] = value
			sources[path] = layer
		}
	}
}

// clearSources forgets path and every leaf under it.
func clearSources(sources map[string]Layer, path string) {
	delete(sources, path)
	for p := range sources {
		if len(p) > len(path) && p[:len(path)+1] == path+"." {
			delete(sources, p)
		}
	}
}
