package desktop

import (
	"bytes"
	"image/png"
	"testing"
)

func TestAppIconPayloadsAndThemeSync(t *testing.T) {
	for _, goos := range []string{"darwin", "windows", "linux"} {
		light := appIconPayload(goos, false)
		darkBytes := appIconPayload(goos, true)
		if len(light) == 0 || len(darkBytes) == 0 {
			t.Fatalf("%s icon payload is empty", goos)
		}
		if bytes.Equal(light, darkBytes) {
			t.Fatalf("%s light and dark icon payloads must differ", goos)
		}
		for label, raw := range map[string][]byte{"light": light, "dark": darkBytes} {
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("%s %s icon is not a valid PNG: %v", goos, label, err)
			}
			if img.Bounds().Dx() != 256 || img.Bounds().Dy() != 256 {
				t.Fatalf("%s %s icon size = %v, want 256x256", goos, label, img.Bounds())
			}
			if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
				t.Fatalf("%s %s icon corner (0,0) should be transparent", goos, label)
			}
		}
	}

	var calls []bool
	a := &App{
		iconApply: func(isDark bool, payload []byte) {
			if len(payload) == 0 {
				t.Fatal("empty icon payload")
			}
			calls = append(calls, isDark)
		},
	}
	a.syncAppIcon(false)
	a.syncAppIcon(false) // deduplicated
	a.syncAppIcon(true)
	a.syncAppIcon(true) // deduplicated
	a.syncAppIcon(false)
	if len(calls) != 3 || calls[0] != false || calls[1] != true || calls[2] != false {
		t.Fatalf("syncAppIcon calls = %v, want [false true false]", calls)
	}

	dark = false
	lightMark := carrelMarkImage()
	dark = true
	darkMark := carrelMarkImage()
	if lightMark == nil || darkMark == nil || lightMark == darkMark {
		t.Fatalf("carrelMarkImage did not switch between light and dark marks")
	}
}
