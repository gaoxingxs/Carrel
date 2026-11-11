// Builds the application's icon using the same native vector renderer as the UI.
package main

import (
	"github.com/egoist/mygo/ui"
	"image/png"
	"log"
	"os"
)

func main() {
	icon := ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.7" stroke-linecap="round" stroke-linejoin="round"><path d="m5 5 7 4 7-4v14l-7-4-7 4Z"/><path d="M12 9v6"/></svg>`))
	img := ui.Render(func(c *ui.Context) {
		ui.Box(c).Fill().Padding(40).Children(func() {
			ui.Box(c).Fill().Radius(104).Background(ui.Hex("#191c23")).Border(3, ui.Hex("#2a2f3a")).Center().Children(func() { ui.Icon(c, icon).Size(330, 330).TextColor(ui.Hex("#a5b4fc")) })
		})
	}, 512, 512, 1)
	if err := os.MkdirAll("resources", 0755); err != nil {
		log.Fatal(err)
	}
	f, err := os.Create("resources/icon.png")
	if err != nil {
		log.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, img); err != nil {
		log.Fatal(err)
	}
}
