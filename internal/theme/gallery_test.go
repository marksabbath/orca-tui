package theme

import (
	"html"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGalleryHasACardPerThemeInPickerOrder(t *testing.T) {
	page := GalleryHTML()
	pos := 0
	for _, th := range Builtins() {
		i := strings.Index(page[pos:], `data-theme="`+th.Name+`"`)
		if i < 0 {
			t.Fatalf("no card for %s after offset %d (missing or out of order)", th.Name, pos)
		}
		pos += i
		end := strings.Index(page[pos:], "</article>")
		if end < 0 {
			t.Fatalf("card %s is not closed", th.Name)
		}
		card := page[pos : pos+end]
		info, _ := InfoFor(th.Name)
		want := []string{
			html.EscapeString(th.Label()), `theme = "` + th.Name + `"`,
			html.EscapeString(info.Group), html.EscapeString(info.License), html.EscapeString(info.Source),
			"NEEDS YOU", "NORMAL", `class="usage"`, `class="status"`, `class="pane side"`,
			`class="msg you"`, `class="msg bot"`,
		}
		for _, v := range fields(th) {
			want = append(want, v)
		}
		for _, w := range want {
			if !strings.Contains(card, w) {
				t.Errorf("card %s lacks %q", th.Name, w)
			}
		}
	}
}

func TestGalleryHasAHeadingPerGroup(t *testing.T) {
	page := GalleryHTML()
	for _, g := range Groups {
		if !strings.Contains(page, "<h2>"+html.EscapeString(g)) {
			t.Errorf("no heading for group %q", g)
		}
	}
}

func TestGalleryIsSelfContained(t *testing.T) {
	page := GalleryHTML()
	for _, bad := range []string{"http://", "https://", "<link", "src=", "@import", "url(", "ZgotmplZ"} {
		if strings.Contains(page, bad) {
			t.Errorf("gallery contains %q", bad)
		}
	}
	if !strings.HasPrefix(page, "<!doctype html>") || !strings.Contains(page, "<style>") {
		t.Error("want a full page with inline CSS")
	}
}

func TestGalleryFileIsUpToDate(t *testing.T) {
	path := filepath.Join("..", "..", "docs", "themes.html")
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v; run: go run ./internal/theme/cmd/gallery", err)
	}
	if string(got) != GalleryHTML() {
		t.Fatal("docs/themes.html is stale; run: go run ./internal/theme/cmd/gallery")
	}
}
