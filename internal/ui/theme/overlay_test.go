package theme

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func TestOverlayPositions(t *testing.T) {
	base := strings.Join([]string{"aaaaaaaa", "bbbbbbbb", "cccccccc", "dddddddd"}, "\n")
	got := ansi.Strip(Overlay(base, "XX\nYY", 3, 1))
	want := "aaaaaaaa\nbbbXXbbb\ncccYYccc\ndddddddd"
	if got != want {
		t.Fatalf("got\n%s\nwant\n%s", got, want)
	}
	got = ansi.Strip(Center(base, "Z"))
	if strings.Split(got, "\n")[1] != "bbbZbbbb" {
		t.Fatalf("center:\n%s", got)
	}
}
