package tui

import (
	"bytes"
	"strings"
	"testing"
	"unicode"

	"github.com/charmbracelet/huh"
)

// The linchpin of dual-use: under --no-input, a required field whose bound value
// is unset must fail with a clear error (never hang, never silently pass). This
// guards the subtle bug where Validate(Required(...)) was a no-op because a
// field's Error() is only populated after its validator runs.

func TestForm_NoInput_MissingRequiredFails(t *testing.T) {
	var name string // empty: the flag was never provided
	err := Form(true).
		Field(huh.NewInput().Title("Name").Value(&name).Validate(Required("name"))).
		Run()
	if err == nil {
		t.Fatal("want error for missing required field under --no-input")
	}
	if !strings.Contains(err.Error(), "name is required") {
		t.Fatalf("error should name the missing field, got: %v", err)
	}
}

func TestForm_NoInput_SatisfiedRequiredPasses(t *testing.T) {
	name := "Pro" // as if set via --name flag before the form was built
	err := Form(true).
		Field(huh.NewInput().Title("Name").Value(&name).Validate(Required("name"))).
		Run()
	if err != nil {
		t.Fatalf("a satisfied required field should pass under --no-input, got: %v", err)
	}
	if name != "Pro" {
		t.Fatalf("validation must not clobber the bound value, got %q", name)
	}
}

func TestConfirmField_SanitizesTitle(t *testing.T) {
	asciiProfile(t)
	badTitle := "Permanently delete paywall Hero\x1b]52;c;dGVzdA==\x07\x1b[1A\x1b[2K\u202e\u200b\nfake?"
	var ok bool
	c := confirmField(badTitle, &ok)
	c.WithTheme(BrandTheme())
	c.Focus()

	for name, render := range map[string]func() string{
		"view": func() string { return c.View() },
		"accessible": func() string {
			var out bytes.Buffer
			if err := c.RunAccessible(&out, strings.NewReader("n\n")); err != nil {
				t.Fatalf("RunAccessible: %v", err)
			}
			return out.String()
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := render()
			if strings.ContainsAny(got, "\x1b\x07") {
				t.Errorf("confirm rendered raw control bytes:\n%q", got)
			}
			for _, r := range got {
				if unicode.In(r, unicode.Bidi_Control, unicode.Cf, unicode.Zl, unicode.Zp) {
					t.Errorf("confirm rendered raw U+%04X:\n%q", r, got)
				}
			}
			if !strings.Contains(got, "Permanently delete paywall Hero") || !strings.Contains(got, "fake?") {
				t.Errorf("confirm lost visible title text:\n%q", got)
			}
		})
	}
}

func TestConfirmDefault_NoInput_SanitizesMessage(t *testing.T) {
	_, err := ConfirmDefault(true, "Delete paywall \x1b]0;title\x07\x1b[2J\u202eHero\nNext?", false)
	if err == nil {
		t.Fatal("expected error under --no-input")
	}
	got := err.Error()
	if strings.ContainsAny(got, "\x1b\x07\n") {
		t.Errorf("non-interactive confirm error retained raw control bytes: %q", got)
	}
	for _, r := range got {
		if unicode.In(r, unicode.Bidi_Control, unicode.Cf, unicode.Zl, unicode.Zp) {
			t.Errorf("non-interactive confirm error retained raw U+%04X: %q", r, got)
		}
	}
	if !strings.Contains(got, "Hero Next?") {
		t.Errorf("confirm error lost visible text: %q", got)
	}
}
