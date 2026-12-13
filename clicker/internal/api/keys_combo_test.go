package api

import (
	"encoding/json"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/vibium/clicker/internal/bidi"
)

type sentCommand struct {
	method string
	params map[string]interface{}
}

// keySession records the BiDi commands sent and can fail one method.
type keySession struct {
	sent   []sentCommand
	failOn string
}

func (k *keySession) SendBidiCommand(method string, params map[string]interface{}) (json.RawMessage, error) {
	k.sent = append(k.sent, sentCommand{method, params})
	if method == k.failOn {
		return nil, errors.New("BiDi error: invalid argument")
	}
	return json.RawMessage(`{"result":{}}`), nil
}

func (k *keySession) SendBidiCommandWithTimeout(method string, params map[string]interface{}, _ time.Duration) (json.RawMessage, error) {
	return k.SendBidiCommand(method, params)
}
func (k *keySession) GetContextID() (string, error)  { return "ctx", nil }
func (k *keySession) SetLastElementBox(*BoxInfo)     {}
func (k *keySession) NavTracker() *NavigationTracker { return nil }

var (
	ctrl  = bidi.ResolveKey("Control")
	shift = bidi.ResolveKey("Shift")
	enter = bidi.ResolveKey("Enter")
)

func keyActions(t *testing.T, c sentCommand) []map[string]interface{} {
	t.Helper()
	sources := c.params["actions"].([]map[string]interface{})
	return sources[0]["actions"].([]map[string]interface{})
}

func TestPressKeyActions(t *testing.T) {
	s := &keySession{}
	if err := PressKey(s, "ctx", "Control+Shift+a"); err != nil {
		t.Fatal(err)
	}
	if len(s.sent) != 1 || s.sent[0].method != "input.performActions" {
		t.Fatalf("sent %v, want one input.performActions", s.sent)
	}
	want := []map[string]interface{}{
		{"type": "keyDown", "value": ctrl},
		{"type": "keyDown", "value": shift},
		{"type": "keyDown", "value": "a"},
		{"type": "keyUp", "value": "a"},
		{"type": "keyUp", "value": shift},
		{"type": "keyUp", "value": ctrl},
	}
	if got := keyActions(t, s.sent[0]); !reflect.DeepEqual(got, want) {
		t.Fatalf("actions = %v, want %v", got, want)
	}
}

// A failed performActions must lift the combo's own keys, one keyUp per
// call, last key first, and nothing else.
func TestPressKeyReleasesOnError(t *testing.T) {
	s := &keySession{failOn: "input.performActions"}
	if err := PressKey(s, "ctx", "Control+a"); err == nil {
		t.Fatal("PressKey returned nil for a failed performActions")
	}
	if len(s.sent) != 3 {
		t.Fatalf("sent %d commands, want the press and two keyUps", len(s.sent))
	}
	for i, want := range []string{"a", ctrl} {
		c := s.sent[i+1]
		got := keyActions(t, c)
		if c.method != "input.performActions" || c.params["context"] != "ctx" ||
			!reflect.DeepEqual(got, []map[string]interface{}{{"type": "keyUp", "value": want}}) {
			t.Fatalf("release %d = %s %v %v, want one keyUp %q", i, c.method, c.params["context"], got, want)
		}
	}
}

func TestPressKeyRefusesBeforeSending(t *testing.T) {
	for _, key := range []string{"Control+Bogus", "enter", " + "} {
		s := &keySession{}
		if err := PressKey(s, "ctx", key); err == nil || len(s.sent) != 0 {
			t.Errorf("PressKey(%q): err=%v, sent %v; want an error and nothing sent", key, err, s.sent)
		}
	}
}

func TestPressOnRefusesBeforeClicking(t *testing.T) {
	s := &keySession{}
	if err := PressOn(s, "ctx", ElementParams{Selector: "#b"}, "Control+Bogus"); err == nil || len(s.sent) != 0 {
		t.Fatalf("PressOn: err=%v, sent %v; want an error and nothing sent", err, s.sent)
	}
}

func TestKeyComboParts(t *testing.T) {
	ok := []struct {
		key  string
		want []string
	}{
		{"a", []string{"a"}},
		{" ", []string{" "}},
		{"Enter", []string{enter}},
		{"Control+a", []string{ctrl, "a"}},
		{"Control + a", []string{ctrl, "a"}},
		// One grapheme, several code points: the engine decides.
		{"é", []string{"é"}},
		{"👍🏽", []string{"👍🏽"}},
		// A single key is not trimmed.
		{"\t", []string{"\t"}},
		{"\u00a0", []string{"\u00a0"}},
	}
	for _, tt := range ok {
		got, err := keyComboParts(tt.key)
		if err != nil || !reflect.DeepEqual(got, tt.want) {
			t.Errorf("keyComboParts(%q) = %q, %v; want %q", tt.key, got, err, tt.want)
		}
	}

	for _, key := range []string{"", "Bogus", "Control+Bogus", "enter", "Ctrl+a", "Control+", " + "} {
		if got, err := keyComboParts(key); err == nil {
			t.Errorf("keyComboParts(%q) = %q, want an error", key, got)
		}
	}
}
