package layered

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/war-apps/nerv-kit-by-gentle-ai/atomicfile"
	"github.com/war-apps/nerv-kit-by-gentle-ai/runner"
	"github.com/war-apps/nerv-kit-by-gentle-ai/yamldoc"
)

// IgnoreLine is the .gitignore line that keeps every tool's local file,
// and the backups Save takes of it, out of git.
const IgnoreLine = ".ai-workflow/*.local.yaml*"

// ignoreProbes are the names git must ignore: a local file and a backup of
// one.
var ignoreProbes = []string{".ai-workflow/x.local.yaml", ".ai-workflow/x.local.yaml.bak-configure-20261215-1000"}

// ErrPersonalInRepo is wrapped by Save's refusal to put a personal key in
// the repository file.
var ErrPersonalInRepo = errors.New("personal key cannot be saved to the repository file")

// ErrNoRepository is Save's answer for the repo or local scope outside a
// repository.
var ErrNoRepository = errors.New("not inside an initialized repository")

type personalError struct{ key string }

func (e personalError) Error() string {
	return e.key + " is personal: save it with --scope local or --scope global"
}

func (e personalError) Is(target error) bool { return target == ErrPersonalInRepo }

// EnsureIgnored makes git ignore the local files of the repository at
// root and their backups: unless git already ignores both
// ".ai-workflow/x.local.yaml" and a backup of it, it appends IgnoreLine to
// "<root>/.gitignore" (creating it), on a line of its own.
// changed reports whether .gitignore was written.
func EnsureIgnored(ctx context.Context, r runner.Runner, root string) (changed bool, err error) {
	ignored := true
	for _, probe := range ignoreProbes {
		_, stderr, code, err := r.Run(ctx, "git", "-C", root, "check-ignore", "-q", probe)
		if err != nil {
			return false, err
		}
		switch code {
		case 0:
		case 1:
			ignored = false
		default:
			return false, fmt.Errorf("git check-ignore in %s: exit %d: %s", root, code, strings.TrimSpace(stderr))
		}
	}
	if ignored {
		return false, nil
	}
	path := filepath.Join(root, ".gitignore")
	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	text := string(existing)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return true, atomicfile.Write(path, []byte(text+IgnoreLine+"\n"), 0o644)
}

// Save sets the dotted scalar key to value in the file of scope (Global,
// Repo or Local), keeping the rest of the file byte for byte. It creates
// the file when missing, backs up an existing one, and writes nothing when
// the text does not change. The global and local files, which hold
// personal keys, are written mode 0600. Repo and
// Local need a repository (ErrNoRepository); Repo refuses a personal key
// (ErrPersonalInRepo); Local first makes git ignore local files.
func Save(ctx context.Context, r runner.Runner, p Paths, scope Layer, key, value string, rules Rules, now time.Time) (written bool, err error) {
	var path string
	mode := fs.FileMode(0o644)
	switch scope {
	case Global:
		path, mode = p.Global, 0o600
	case Repo, Local:
		if p.Root == "" {
			return false, ErrNoRepository
		}
		if scope == Repo {
			if rules.personalOrUnder(key) {
				return false, personalError{key}
			}
			path = p.Repo
		} else {
			if _, err := EnsureIgnored(ctx, r, p.Root); err != nil {
				return false, err
			}
			path, mode = p.Local, 0o600
		}
	default:
		return false, fmt.Errorf("unknown scope %q", scope)
	}

	existing, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	doc := yamldoc.Parse(string(existing))
	doc.SetScalar(key, value)
	updated := doc.String()
	if len(existing) == 0 {
		// The editor separates an appended block from what precedes it;
		// a new file has nothing before it.
		updated = strings.TrimLeft(updated, "\r\n")
	}
	if updated == string(existing) {
		return false, nil
	}
	if _, err := atomicfile.Save(path, []byte(updated), atomicfile.Options{Now: now, BackupSuffix: "bak-configure-"}); err != nil {
		return false, err
	}
	if err := os.Chmod(path, mode); err != nil {
		return false, err
	}
	return true, nil
}
