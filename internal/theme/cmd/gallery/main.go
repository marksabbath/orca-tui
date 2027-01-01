// Command gallery writes docs/themes.html from the built-in theme definitions.
//
//	go run ./internal/theme/cmd/gallery            # writes docs/themes.html
//	go run ./internal/theme/cmd/gallery -o out.html
package main

import (
	"flag"
	"fmt"
	"os"

	"github.com/marksabbath/orca-tui/internal/theme"
)

func main() {
	out := flag.String("o", "docs/themes.html", "output file")
	flag.Parse()
	if err := os.WriteFile(*out, []byte(theme.GalleryHTML()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "gallery:", err)
		os.Exit(1)
	}
	fmt.Println("wrote", *out)
}
