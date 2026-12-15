package layered_test

import (
	"bufio"
	"bytes"
	"reflect"
	"strings"
	"testing"

	"github.com/war-apps/nerv-kit-by-gentle-ai/layered"
)

var all = []layered.Layer{layered.Global, layered.Repo, layered.Local}

func ask(answers string, allowed []layered.Layer, def layered.Layer) (layered.Layer, string, error) {
	var out bytes.Buffer
	got, err := layered.AskScope(bufio.NewReader(strings.NewReader(answers)), &out, allowed, def)
	return got, out.String(), err
}

func TestAllowed(t *testing.T) {
	for _, c := range []struct {
		initialized, personal bool
		want                  []layered.Layer
	}{
		{false, false, []layered.Layer{layered.Global}},
		{false, true, []layered.Layer{layered.Global}},
		{true, false, all},
		{true, true, []layered.Layer{layered.Global, layered.Local}},
	} {
		if got := layered.Allowed(c.initialized, c.personal); !reflect.DeepEqual(got, c.want) {
			t.Errorf("Allowed(%v, %v) = %v, want %v", c.initialized, c.personal, got, c.want)
		}
	}
}

func TestAskScope_PromptText(t *testing.T) {
	if _, out, _ := ask("\n", all, layered.Global); out != "Save to: [g]lobal, [r]epository (shared), [l]ocal (only me) [g]: " {
		t.Errorf("prompt = %q", out)
	}
	if _, out, _ := ask("\n", []layered.Layer{layered.Global, layered.Local}, layered.Local); out != "Save to: [g]lobal, [l]ocal (only me) [l]: " {
		t.Errorf("prompt = %q", out)
	}
}

func TestAskScope_Answers(t *testing.T) {
	for answer, want := range map[string]layered.Layer{
		"\n": layered.Global, "": layered.Global, "r\n": layered.Repo, "L\n": layered.Local,
		"repository\n": layered.Repo, " local \n": layered.Local, "global\n": layered.Global,
	} {
		if got, _, err := ask(answer, all, layered.Global); err != nil || got != want {
			t.Errorf("answer %q: %s, %v; want %s", answer, got, err, want)
		}
	}
}

func TestAskScope_RejectsDisallowedThenAccepts(t *testing.T) {
	got, out, err := ask("r\nl\n", []layered.Layer{layered.Global, layered.Local}, layered.Global)
	if err != nil || got != layered.Local {
		t.Errorf("got %s, %v", got, err)
	}
	if strings.Count(out, "Save to:") != 2 {
		t.Errorf("output = %q, want the prompt twice", out)
	}
}

func TestAskScope_GivesUpAfterThree(t *testing.T) {
	if _, _, err := ask("x\ny\nz\n", all, layered.Global); err == nil || err.Error() != "no valid scope chosen" {
		t.Errorf("err = %v", err)
	}
}

func TestAskScope_SingleChoiceDoesNotAsk(t *testing.T) {
	got, out, err := ask("", []layered.Layer{layered.Global}, layered.Global)
	if err != nil || got != layered.Global || out != "" {
		t.Errorf("got %s, out %q, err %v", got, out, err)
	}
}
