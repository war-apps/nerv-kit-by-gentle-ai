// Package layered resolves a NERV ecosystem tool's configuration from three
// layers, highest first:
//
//  1. local: "<root>/.ai-workflow/<tool>.local.yaml", only on this machine
//     (kept out of git; see EnsureIgnored);
//  2. repository: "<root>/.ai-workflow/<tool>.yaml", committed;
//  3. global: "<UserConfigDir>/ai-workflow/<tool>.yaml".
//
// Mappings merge key by key; a scalar or a list in a higher layer replaces
// the lower one whole. A personal key (Rules.Personal) is never taken from
// the repository layer: a committed file must not redirect anyone's
// credentials or identity. A repository-only key (Rules.RepoOnly) is taken
// from the repository layer alone.
package layered

import "strings"

// Layer names where a resolved value came from, and where Save writes.
type Layer string

// The layers, lowest first. Default is a key no layer set.
const (
	Default Layer = "default"
	Global  Layer = "global"
	Repo    Layer = "repo"
	Local   Layer = "local"
)

// Paths are one tool's three layer files.
type Paths struct {
	// Tool is the file's base name: "config", "task" or "release".
	Tool string
	// Root is the repository root; "" outside a repository.
	Root string
	// Global is the global file.
	Global string
	// Repo is the repository file; "" outside a repository.
	Repo string
	// Local is the local file to read and write; "" outside a repository.
	Local string
}

// Rules classify key paths. A path is dotted, in lower case, with "[]"
// standing for any list item ("deploy.targets[].config.ssh_key"). A nil
// func matches no path.
type Rules struct {
	// Personal keys are read from the local and global layers only.
	Personal func(path string) bool
	// RepoOnly keys are read from the repository layer only.
	RepoOnly func(path string) bool
}

// The rules see paths in lower case: YAML keys are case-sensitive, but a
// consumer that decodes Values case-insensitively (encoding/json) would
// read "SSH_KEY" as "ssh_key", so the filters must not tell them apart.
func (r Rules) personal(path string) bool {
	return r.Personal != nil && r.Personal(strings.ToLower(path))
}

func (r Rules) repoOnly(path string) bool {
	return r.RepoOnly != nil && r.RepoOnly(strings.ToLower(path))
}

// personalOrUnder reports whether key, or any mapping it sits under, is
// personal.
func (r Rules) personalOrUnder(key string) bool {
	segments := strings.Split(key, ".")
	for i := range segments {
		if r.personal(strings.Join(segments[:i+1], ".")) {
			return true
		}
	}
	return false
}

// Resolved is the merged configuration.
type Resolved struct {
	// Values is the merged tree.
	Values map[string]any
	// Sources maps each leaf's dotted path to the layer that set it; a
	// list is one leaf.
	Sources map[string]Layer
	// Warnings are personal keys found, and ignored, in the repository
	// layer.
	Warnings []string
}
