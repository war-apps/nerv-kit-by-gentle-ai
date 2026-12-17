package layered

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/war-apps/nerv-kit-by-gentle-ai/atomicfile"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
)

// ErrNotInitialized refuses a repository migration outside an initialized
// repository (Paths.Repo empty).
var ErrNotInitialized = errors.New("repository not initialized")

// MigrateAction is what a migration did with one key.
type MigrateAction string

const (
	// Move moved the key to the layer it belongs in.
	Move MigrateAction = "move"
	// Drop removed a personal key from the repository file without copying
	// its value anywhere.
	Drop MigrateAction = "drop"
	// KeepLocal dropped a personal key from the repository file because the
	// local file already sets it.
	KeepLocal MigrateAction = "keep-local"
	// Report removed a personal key inside a list item from the repository
	// file: the local layer replaces a list whole, so it is not copied and
	// the user sets it again where the tool reads it.
	Report MigrateAction = "report"
	// DropDuplicate dropped a defaults: key the top level already sets to
	// the same value.
	DropDuplicate MigrateAction = "drop-duplicate"
	// KeepTopLevel dropped a defaults: key whose top-level value differs
	// and was kept.
	KeepTopLevel MigrateAction = "keep-top-level"
	// UseDefaults replaced a top-level value with the defaults: one.
	UseDefaults MigrateAction = "use-defaults"
)

// MigrateChange is one key's outcome. From is the value that left its
// place; To is where it went, or the value kept instead.
type MigrateChange struct {
	Action MigrateAction `json:"action"`
	Key    string        `json:"key"`
	From   string        `json:"from"`
	To     string        `json:"to"`
}

// MigrateReport lists a migration's changes, the files it wrote and the
// backup it took, if any.
type MigrateReport struct {
	Changes []MigrateChange `json:"changes"`
	Written []string        `json:"written"`
	Backup  string          `json:"backup,omitempty"`
}

// migrateBackupSuffix names the backups the migrations take.
const migrateBackupSuffix = "bak-migrate-"

// writeRepo writes the repository file; saveLocal writes the local file,
// backing up an existing one next to it. Tests replace them to fail a
// write.
var (
	writeRepo = atomicfile.Write
	saveLocal = func(path string, data []byte, now time.Time) (string, error) {
		return atomicfile.Save(path, data, atomicfile.Options{Now: now, BackupSuffix: migrateBackupSuffix})
	}
)

// MovePersonal removes every personal key (rules.Personal) from the
// repository file of p: a committed file must not set anyone's personal
// settings. The repository file is untrusted (anyone who can commit wrote
// it), so a value is copied into this user's local file only when confirm
// says yes for it; a nil confirm (no terminal) copies nothing, and the
// report lists the dropped values so the user can set their own. A value
// the local file already sets is kept. A personal key inside a list item
// is removed and reported (Report), never copied: the local layer replaces
// a list whole. The repository file gets no backup (git history is its
// backup); an existing local file is backed up next to itself as
// <file>.bak-migrate-<ts>, which IgnoreLine covers. A symlinked or tracked
// local file, or a symlinked repository file, directory or .gitignore, is
// refused before anything is written, and a failed write restores both
// files.
func MovePersonal(ctx context.Context, r runner.Runner, p Paths, rules Rules, now time.Time, dryRun bool, confirm func(key, value string) (bool, error)) (MigrateReport, error) {
	if p.Repo == "" || p.Root == "" {
		return MigrateReport{}, ErrNotInitialized
	}
	if err := checkMigrateTargets(ctx, r, p); err != nil {
		return MigrateReport{}, err
	}
	repoDoc, repoMap, _, err := loadMapping(p.Repo)
	if err != nil {
		return MigrateReport{}, err
	}
	isPersonal := func(path []string) bool { return rules.personal(strings.Join(path, ".")) }
	var personal [][]string
	var inLists []listKey
	collectPersonal(repoMap, nil, false, isPersonal, &personal, &inLists)
	if len(personal) == 0 && len(inLists) == 0 {
		return MigrateReport{}, nil
	}

	localDoc, localMap, localExisted, err := loadMapping(p.Local)
	if err != nil {
		return MigrateReport{}, err
	}
	localName := filepath.ToSlash(filepath.Join(filepath.Base(filepath.Dir(p.Local)), filepath.Base(p.Local)))
	var rep MigrateReport
	copied := false
	for _, path := range personal {
		key := strings.Join(path, ".")
		value := lookupPath(repoMap, path)
		if kept := lookupPath(localMap, path); kept != nil {
			rep.Changes = append(rep.Changes, MigrateChange{KeepLocal, key, nodeText(value), nodeText(kept)})
			removePath(repoMap, path)
			continue
		}
		yes := false
		if confirm != nil && !dryRun {
			if yes, err = confirm(key, nodeText(value)); err != nil {
				return MigrateReport{}, err
			}
		}
		if yes {
			putPath(localMap, path, value)
			copied = true
			rep.Changes = append(rep.Changes, MigrateChange{Move, key, nodeText(value), localName})
		} else {
			rep.Changes = append(rep.Changes, MigrateChange{Drop, key, nodeText(value), ""})
		}
		removePath(repoMap, path)
	}
	for _, lk := range inLists {
		rep.Changes = append(rep.Changes, MigrateChange{Report, lk.key, nodeText(lk.parent.Content[lk.at+1]), ""})
	}
	// Removed last, from the highest index down, so every recorded index
	// still points at its key.
	for i := len(inLists) - 1; i >= 0; i-- {
		lk := inLists[i]
		lk.parent.Content = append(lk.parent.Content[:lk.at], lk.parent.Content[lk.at+2:]...)
	}
	if dryRun {
		return rep, nil
	}

	originalRepo, err := os.ReadFile(p.Repo)
	if err != nil {
		return MigrateReport{}, err
	}
	if copied {
		// The repository that holds the local file must ignore it (the main
		// worktree's, when Discover fell back to it).
		if _, err := EnsureIgnored(ctx, r, filepath.Dir(filepath.Dir(p.Local))); err != nil {
			return MigrateReport{}, err
		}
	}
	if err := writeRepo(p.Repo, encodeMapping(repoDoc, repoMap), 0o644); err != nil {
		return MigrateReport{}, err
	}
	rep.Written = []string{p.Repo}
	if copied {
		backup, err := saveLocal(p.Local, encodeMapping(localDoc, localMap), now)
		if err != nil {
			_ = writeRepo(p.Repo, originalRepo, 0o644)
			if !localExisted {
				_ = os.Remove(p.Local)
			}
			return MigrateReport{}, fmt.Errorf("%w (the repository file was restored)", err)
		}
		if err := os.Chmod(p.Local, 0o600); err != nil {
			return MigrateReport{}, err
		}
		rep.Written = append(rep.Written, p.Local)
		rep.Backup = backup
	}
	return rep, nil
}

// FoldDefaults moves the defaults: block of the global file at path into
// its top level and removes defaults:. Where both set a key to different
// values, ask decides (true takes the defaults: value); a nil ask keeps
// the top-level value. Mappings on both sides are folded key by key. The
// file is backed up as <file>.bak-migrate-<ts> and written mode 0600. A
// missing file, or one without defaults:, is left alone; a defaults: that
// is a scalar or a list is refused, the file unchanged.
func FoldDefaults(path string, now time.Time, dryRun bool, ask func(key, top, def string) (bool, error)) (MigrateReport, error) {
	doc, top, _, err := loadMapping(path)
	if err != nil {
		return MigrateReport{}, err
	}
	i := keyIndex(top, "defaults")
	if i < 0 {
		return MigrateReport{}, nil
	}
	var rep MigrateReport
	switch defaults := top.Content[i+1]; {
	case defaults.Kind == yaml.MappingNode:
		if err := foldDefaults(top, defaults, nil, ask, &rep); err != nil {
			return MigrateReport{}, err
		}
	case defaults.Tag != "!!null":
		// A scalar or list has no keys to fold; deleting it would lose
		// the user's value without a word.
		return MigrateReport{}, fmt.Errorf("%s: defaults: is not a mapping: move its value by hand", path)
	}
	top.Content = append(top.Content[:i], top.Content[i+2:]...)
	if dryRun {
		return rep, nil
	}
	backup, err := atomicfile.Save(path, encodeMapping(doc, top), atomicfile.Options{Now: now, BackupSuffix: migrateBackupSuffix})
	if err != nil {
		return MigrateReport{}, err
	}
	if err := os.Chmod(path, 0o600); err != nil {
		return MigrateReport{}, err
	}
	rep.Written, rep.Backup = []string{path}, backup
	return rep, nil
}

// foldDefaults merges the defaults mapping def into top, recursing where both hold
// a mapping.
func foldDefaults(top, def *yaml.Node, prefix []string, ask func(key, top, def string) (bool, error), rep *MigrateReport) error {
	for j := 0; j+1 < len(def.Content); j += 2 {
		k, v := def.Content[j], def.Content[j+1]
		path := append(append([]string{}, prefix...), k.Value)
		key := strings.Join(path, ".")
		i := keyIndex(top, k.Value)
		switch {
		case i < 0:
			top.Content = append(top.Content, k, v)
			rep.Changes = append(rep.Changes, MigrateChange{Move, key, "defaults." + key, key})
		case top.Content[i+1].Kind == yaml.MappingNode && v.Kind == yaml.MappingNode:
			if err := foldDefaults(top.Content[i+1], v, path, ask, rep); err != nil {
				return err
			}
		case nodeText(top.Content[i+1]) == nodeText(v):
			rep.Changes = append(rep.Changes, MigrateChange{DropDuplicate, key, "defaults." + key, key})
		default:
			useDefaults := false
			if ask != nil {
				var err error
				if useDefaults, err = ask(key, nodeText(top.Content[i+1]), nodeText(v)); err != nil {
					return err
				}
			}
			if useDefaults {
				rep.Changes = append(rep.Changes, MigrateChange{UseDefaults, key, nodeText(top.Content[i+1]), nodeText(v)})
				top.Content[i+1] = v
			} else {
				rep.Changes = append(rep.Changes, MigrateChange{KeepTopLevel, key, nodeText(v), nodeText(top.Content[i+1])})
			}
		}
	}
	return nil
}

// checkMigrateTargets refuses, before anything is written, a symlinked
// repository directory or file, local directory or file, or .gitignore (a
// repository could point them anywhere) and a local file git tracks or
// cannot vouch for (whoever committed it wrote it, not this user). In a
// linked worktree the local file may be the main worktree's: its own
// directory and repository are the ones checked.
func checkMigrateTargets(ctx context.Context, r runner.Runner, p Paths) error {
	localDir := filepath.Dir(p.Local)
	localRoot := filepath.Dir(localDir)
	for _, path := range []string{filepath.Dir(p.Repo), p.Repo, filepath.Join(p.Root, ".gitignore"), localDir, p.Local, filepath.Join(localRoot, ".gitignore")} {
		if info, err := os.Lstat(path); err == nil && info.Mode()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%s is a symlink: refusing to write through it", path)
		}
	}
	if _, err := os.Lstat(p.Local); err != nil {
		return nil
	}
	want := filepath.Base(localDir) + "/" + filepath.Base(p.Local)
	// :(icase) matches the directory in any case (a case-insensitive file
	// system opens a committed .AI-WORKFLOW as .ai-workflow); a gitlink at
	// the directory itself is listed as the directory's own path.
	stdout, stderr, code, err := r.Run(ctx, "git", "-C", localRoot, "ls-files", "-z", "--", ":(icase)"+filepath.Base(localDir))
	if err != nil || code != 0 {
		return fmt.Errorf("cannot tell whether %s is tracked by git (%s): refusing to migrate", p.Local, strings.TrimSpace(stderr))
	}
	for _, tracked := range strings.Split(stdout, "\x00") {
		if strings.EqualFold(tracked, want) || strings.EqualFold(tracked, filepath.Base(localDir)) {
			return fmt.Errorf("%s is tracked by git: a local file belongs to one user and must not be committed (run git rm --cached %s)", p.Local, tracked)
		}
	}
	return nil
}

// listKey is a personal key inside a list item: the mapping holding it and
// the key's index in that mapping's Content.
type listKey struct {
	key    string
	parent *yaml.Node
	at     int
}

// collectPersonal appends every personal path under m to out, without
// descending below a match; under a list ("[]" segment) a match goes to
// lists instead.
func collectPersonal(m *yaml.Node, prefix []string, inList bool, personal func([]string) bool, out *[][]string, lists *[]listKey) {
	for j := 0; j+1 < len(m.Content); j += 2 {
		path := append(append([]string{}, prefix...), m.Content[j].Value)
		value := m.Content[j+1]
		switch {
		case personal(path) && inList:
			*lists = append(*lists, listKey{strings.Join(path, "."), m, j})
		case personal(path):
			*out = append(*out, path)
		case value.Kind == yaml.MappingNode:
			collectPersonal(value, path, inList, personal, out, lists)
		case value.Kind == yaml.SequenceNode:
			itemPath := append(append([]string{}, path[:len(path)-1]...), path[len(path)-1]+"[]")
			for _, item := range value.Content {
				if item.Kind == yaml.MappingNode {
					collectPersonal(item, itemPath, true, personal, out, lists)
				}
			}
		}
	}
}

// loadMapping parses path; a missing or empty file is an empty mapping.
func loadMapping(path string) (doc, mapping *yaml.Node, existed bool, err error) {
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, false, err
	}
	existed = err == nil
	doc = &yaml.Node{}
	if len(bytes.TrimSpace(data)) > 0 {
		if err := yaml.Unmarshal(data, doc); err != nil {
			return nil, nil, false, fmt.Errorf("parsing %s: %w", path, err)
		}
	}
	if doc.Kind != yaml.DocumentNode || len(doc.Content) == 0 {
		doc = &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{{Kind: yaml.MappingNode, Tag: "!!map"}}}
	}
	mapping = doc.Content[0]
	if mapping.Kind != yaml.MappingNode {
		return nil, nil, false, fmt.Errorf("%s is not a mapping", path)
	}
	return doc, mapping, existed, nil
}

// encodeMapping renders doc with two-space indentation; an empty mapping
// is an empty file.
func encodeMapping(doc, mapping *yaml.Node) []byte {
	if len(mapping.Content) == 0 && mapping.HeadComment == "" && doc.HeadComment == "" {
		return nil
	}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	_ = enc.Encode(doc)
	_ = enc.Close()
	return buf.Bytes()
}

// keyIndex is the position of key in mapping m's Content, or -1.
func keyIndex(m *yaml.Node, key string) int {
	for j := 0; j+1 < len(m.Content); j += 2 {
		if m.Content[j].Value == key {
			return j
		}
	}
	return -1
}

// lookupPath returns the value at path under m, or nil.
func lookupPath(m *yaml.Node, path []string) *yaml.Node {
	for i, seg := range path {
		j := keyIndex(m, seg)
		if j < 0 {
			return nil
		}
		if i == len(path)-1 {
			return m.Content[j+1]
		}
		if m = m.Content[j+1]; m.Kind != yaml.MappingNode {
			return nil
		}
	}
	return nil
}

// putPath sets path under m to value, creating mappings on the way.
func putPath(m *yaml.Node, path []string, value *yaml.Node) {
	for i, seg := range path {
		j := keyIndex(m, seg)
		if i == len(path)-1 {
			if j < 0 {
				m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seg}, value)
			} else {
				m.Content[j+1] = value
			}
			return
		}
		if j < 0 || m.Content[j+1].Kind != yaml.MappingNode {
			next := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
			if j < 0 {
				m.Content = append(m.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: seg}, next)
			} else {
				m.Content[j+1] = next
			}
			m = next
			continue
		}
		m = m.Content[j+1]
	}
}

// removePath deletes path under m and every mapping it leaves empty.
func removePath(m *yaml.Node, path []string) {
	j := keyIndex(m, path[0])
	if j < 0 {
		return
	}
	if len(path) > 1 {
		child := m.Content[j+1]
		if child.Kind != yaml.MappingNode {
			return
		}
		removePath(child, path[1:])
		if len(child.Content) > 0 {
			return
		}
	}
	m.Content = append(m.Content[:j], m.Content[j+2:]...)
}

// nodeText is a node's value as a report shows it.
func nodeText(n *yaml.Node) string {
	if n == nil {
		return ""
	}
	if n.Kind == yaml.ScalarNode {
		return n.Value
	}
	out, err := yaml.Marshal(n)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}
