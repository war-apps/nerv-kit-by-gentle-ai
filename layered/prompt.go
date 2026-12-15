package layered

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
)

// choice is how one scope reads in the prompt and in an answer.
type choice struct {
	layer  Layer
	letter string
	word   string
	label  string
}

// choices are the save scopes in prompt order.
var choices = []choice{
	{Global, "g", "global", "[g]lobal"},
	{Repo, "r", "repository", "[r]epository (shared)"},
	{Local, "l", "local", "[l]ocal (only me)"},
}

// Allowed is where a key may be saved: only the global file outside an
// initialized repository; inside one also the repository and local files,
// except the repository file for a personal key.
func Allowed(initialized, personal bool) []Layer {
	if !initialized {
		return []Layer{Global}
	}
	if personal {
		return []Layer{Global, Local}
	}
	return []Layer{Global, Repo, Local}
}

// AskScope asks where to save, listing only allowed (in the order global,
// repository, local) and offering def on an empty answer or end of input.
// It accepts a choice's letter or word, any case. An answer outside allowed
// asks again; the third one gives up. With one allowed choice it returns
// that choice without asking.
func AskScope(in *bufio.Reader, out io.Writer, allowed []Layer, def Layer) (Layer, error) {
	if len(allowed) == 1 {
		return allowed[0], nil
	}
	var labels []string
	defLetter := ""
	for _, c := range choices {
		if contains(allowed, c.layer) {
			labels = append(labels, c.label)
		}
		if c.layer == def {
			defLetter = c.letter
		}
	}
	prompt := "Save to: " + strings.Join(labels, ", ") + " [" + defLetter + "]: "
	for attempt := 0; attempt < 3; attempt++ {
		fmt.Fprint(out, prompt)
		line, err := in.ReadString('\n')
		answer := strings.ToLower(strings.TrimSpace(line))
		if answer == "" {
			if err != nil && !errors.Is(err, io.EOF) {
				return "", err
			}
			return def, nil
		}
		for _, c := range choices {
			if (answer == c.letter || answer == c.word) && contains(allowed, c.layer) {
				return c.layer, nil
			}
		}
		if err != nil {
			break
		}
	}
	return "", errors.New("no valid scope chosen")
}

func contains(layers []Layer, layer Layer) bool {
	for _, l := range layers {
		if l == layer {
			return true
		}
	}
	return false
}
