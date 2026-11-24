package desktop

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/ui"
)

// carrelMark is the app's icon as tools/icon draws it (fold.go): a folded
// indigo C and a terminal's cursor on a softly tinted tile with continuous
// corners. In the dark theme it is fold-dark: the tile at night, the C lit.
// The icon's soft shadows are left out; at the sizes it shows here they
// would not be seen.
var carrelMark = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="52 52 920 920">` +
	`<style>.g{fill:url(#g)}.i{fill:url(#i)}.f{fill:url(#f)}.e{fill:none;stroke:#5b5e80;stroke-opacity:.18;stroke-width:2}` +
	`@media (prefers-color-scheme: dark){.g{fill:url(#gd)}.i{fill:url(#id)}.f{fill:url(#fd)}.e{stroke:#ffffff;stroke-opacity:.12;stroke-width:3}}</style>` +
	`<defs><linearGradient id="g" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#f5f5fa"/><stop offset=".5" stop-color="#eeeff7"/><stop offset=".82" stop-color="#e6e7f1"/><stop offset="1" stop-color="#d8dae8"/></linearGradient>` +
	`<linearGradient id="gd" x1="0" y1="0" x2="0" y2="1"><stop offset="0" stop-color="#2b2d45"/><stop offset=".55" stop-color="#1b1c2e"/><stop offset="1" stop-color="#08080f"/></linearGradient>` +
	`<linearGradient id="i" gradientUnits="userSpaceOnUse" x1="400" y1="230" x2="620" y2="790"><stop offset="0" stop-color="#2f27ad"/><stop offset="1" stop-color="#1c1670"/></linearGradient>` +
	`<linearGradient id="id" gradientUnits="userSpaceOnUse" x1="400" y1="230" x2="620" y2="790"><stop offset="0" stop-color="#8f96ff"/><stop offset="1" stop-color="#5a5ff0"/></linearGradient>` +
	`<linearGradient id="f" gradientUnits="userSpaceOnUse" x1="240" y1="330" x2="360" y2="560"><stop offset="0" stop-color="#a3a9ff"/><stop offset="1" stop-color="#6d73f2"/></linearGradient>` +
	`<linearGradient id="fd" gradientUnits="userSpaceOnUse" x1="240" y1="330" x2="360" y2="560"><stop offset="0" stop-color="#e4e6ff"/><stop offset="1" stop-color="#b6bbff"/></linearGradient></defs>` +
	`<path class="g" d="` + tileOutline() + `"/><path class="e" d="` + tileOutline() + `"/>` +
	// The C, the underside of its fold, and the ribbon after the fold over it.
	`<path class="i" d="` + markOutline(386, 219, 56, 650, 219, 22, 740, 309, 24, 695, 354, 12, 449, 354, 10, 347, 456, 14, 347, 600, 14, 404, 657, 14, 680, 657, 14, 544, 793, 18, 348, 793, 56, 211, 656, 56, 211, 394, 50) + `"/>` +
	`<path class="f" d="` + markOutline(449, 354, 0, 251, 354, 86, 211, 394, 86, 211, 640, 0, 347, 640, 0, 347, 456, 0) + `"/>` +
	`<path class="i" d="` + markOutline(347, 456, 0, 347, 600, 14, 404, 657, 14, 680, 657, 14, 544, 793, 18, 348, 793, 56, 211, 656, 56, 211, 592, 40) + `"/>` +
	`<rect class="i" x="637.1" y="716.2" width="146.7" height="41.4" rx="7.2"/></svg>`))

// markOutline is a closed outline through corners given as x, y and radius
// in tools/icon's mark coordinates, each rounded with a circular arc, placed
// as tools/icon places the mark: at 0.9 about the middle, raised by 10.
func markOutline(v ...float64) string {
	place := func(x, y float64) (float64, float64) { return 512 + (x-513)*.9, 502 + (y-506)*.9 }
	n := len(v) / 3
	var d strings.Builder
	for i := range n {
		x, y, r := v[i*3], v[i*3+1], v[i*3+2]
		p, q := (i+n-1)%n*3, (i+1)%n*3
		ax, ay, bx, by := v[p]-x, v[p+1]-y, v[q]-x, v[q+1]-y
		la, lb := math.Hypot(ax, ay), math.Hypot(bx, by)
		ax, ay, bx, by = ax/la, ay/la, bx/lb, by/lb
		theta := math.Acos(max(-1, min(1, ax*bx+ay*by)))
		t, dist := math.Tan(theta/2), 0.0
		if r > 0 && t > 1e-6 {
			dist = min(r/t, la/2, lb/2)
		}
		h := 4.0 / 3 * math.Tan((math.Pi-theta)/4) * dist * t
		x1, y1 := place(x+ax*dist, y+ay*dist)
		c1x, c1y := place(x+ax*(dist-h), y+ay*(dist-h))
		c2x, c2y := place(x+bx*(dist-h), y+by*(dist-h))
		x2, y2 := place(x+bx*dist, y+by*dist)
		cmd := "L"
		if i == 0 {
			cmd = "M"
		}
		fmt.Fprintf(&d, "%s%.1f %.1fC%.1f %.1f %.1f %.1f %.1f %.1f", cmd, x1, y1, c1x, c1y, c2x, c2y, x2, y2)
	}
	d.WriteString("Z")
	return d.String()
}

// tileOutline is the icon's tile as an SVG path: straight sides, and each
// corner a quarter of a superellipse (exponent 3) reaching 1.53 radii of
// 210 along the sides, as tools/icon bends it.
func tileOutline() string {
	const lo, hi, reach, bend, steps = 52.0, 972.0, 210 * 1.528665, 3.0, 16
	corners := [4][4]float64{{hi - reach, lo + reach, 1, -1}, {hi - reach, hi - reach, 1, 1}, {lo + reach, hi - reach, -1, 1}, {lo + reach, lo + reach, -1, -1}}
	var d strings.Builder
	for i, k := range corners {
		for j := 0; j <= steps; j++ {
			u := float64(j) / steps * math.Pi / 2
			a, b := math.Pow(math.Sin(u), 2/bend), math.Pow(math.Cos(u), 2/bend)
			if i%2 == 1 {
				a, b = b, a
			}
			cmd := "L"
			if i == 0 && j == 0 {
				cmd = "M"
			}
			fmt.Fprintf(&d, "%s%.1f %.1f", cmd, k[0]+k[2]*reach*a, k[1]+k[3]*reach*b)
		}
	}
	d.WriteString("Z")
	return d.String()
}

// The agents' own marks, drawn in currentColor but Gemini's and
// Antigravity's, which are gradients. Claude, OpenAI and Google Gemini are
// from Simple Icons (CC0), Antigravity and CodeBuddy from LobeHub Icons
// (MIT); OpenCode and Pi are their sites' icons.
func logo(viewBox, body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="` + viewBox + `" fill="currentColor">` + body + `</svg>`))
}

var logos = map[string]*ui.SVG{
	"Claude Code": logo("0 0 24 24", `<path d="m4.7144 15.9555 4.7174-2.6471.079-.2307-.079-.1275h-.2307l-.7893-.0486-2.6956-.0729-2.3375-.0971-2.2646-.1214-.5707-.1215-.5343-.7042.0546-.3522.4797-.3218.686.0608 1.5179.1032 2.2767.1578 1.6514.0972 2.4468.255h.3886l.0546-.1579-.1336-.0971-.1032-.0972L6.973 9.8356l-2.55-1.6879-1.3356-.9714-.7225-.4918-.3643-.4614-.1578-1.0078.6557-.7225.8803.0607.2246.0607.8925.686 1.9064 1.4754 2.4893 1.8336.3643.3035.1457-.1032.0182-.0728-.164-.2733-1.3539-2.4467-1.445-2.4893-.6435-1.032-.17-.6194c-.0607-.255-.1032-.4674-.1032-.7285L6.287.1335 6.6997 0l.9957.1336.419.3642.6192 1.4147 1.0018 2.2282 1.5543 3.0296.4553.8985.2429.8318.091.255h.1579v-.1457l.1275-1.706.2368-2.0947.2307-2.6957.0789-.7589.3764-.9107.7468-.4918.5828.2793.4797.686-.0668.4433-.2853 1.8517-.5586 2.9021-.3643 1.9429h.2125l.2429-.2429.9835-1.3053 1.6514-2.0643.7286-.8196.85-.9046.5464-.4311h1.0321l.759 1.1293-.34 1.1657-1.0625 1.3478-.8804 1.1414-1.2628 1.7-.7893 1.36.0729.1093.1882-.0183 2.8535-.607 1.5421-.2794 1.8396-.3157.8318.3886.091.3946-.3278.8075-1.967.4857-2.3072.4614-3.4364.8136-.0425.0304.0486.0607 1.5482.1457.6618.0364h1.621l3.0175.2247.7892.522.4736.6376-.079.4857-1.2142.6193-1.6393-.3886-3.825-.9107-1.3113-.3279h-.1822v.1093l1.0929 1.0686 2.0035 1.8092 2.5075 2.3314.1275.5768-.3218.4554-.34-.0486-2.2039-1.6575-.85-.7468-1.9246-1.621h-.1275v.17l.4432.6496 2.3436 3.5214.1214 1.0807-.17.3521-.6071.2125-.6679-.1214-1.3721-1.9246L14.38 17.959l-1.1414-1.9428-.1397.079-.674 7.2552-.3156.3703-.7286.2793-.6071-.4614-.3218-.7468.3218-1.4753.3886-1.9246.3157-1.53.2853-1.9004.17-.6314-.0121-.0425-.1397.0182-1.4328 1.9672-2.1796 2.9446-1.7243 1.8456-.4128.164-.7164-.3704.0667-.6618.4008-.5889 2.386-3.0357 1.4389-1.882.929-1.0868-.0062-.1579h-.0546l-6.3385 4.1164-1.1293.1457-.4857-.4554.0608-.7467.2307-.2429 1.9064-1.3114Z"/>`),
	"Codex":       logo("0 0 24 24", `<path d="M22.2819 9.8211a5.9847 5.9847 0 0 0-.5157-4.9108 6.0462 6.0462 0 0 0-6.5098-2.9A6.0651 6.0651 0 0 0 4.9807 4.1818a5.9847 5.9847 0 0 0-3.9977 2.9 6.0462 6.0462 0 0 0 .7427 7.0966 5.98 5.98 0 0 0 .511 4.9107 6.051 6.051 0 0 0 6.5146 2.9001A5.9847 5.9847 0 0 0 13.2599 24a6.0557 6.0557 0 0 0 5.7718-4.2058 5.9894 5.9894 0 0 0 3.9977-2.9001 6.0557 6.0557 0 0 0-.7475-7.0729zm-9.022 12.6081a4.4755 4.4755 0 0 1-2.8764-1.0408l.1419-.0804 4.7783-2.7582a.7948.7948 0 0 0 .3927-.6813v-6.7369l2.02 1.1686a.071.071 0 0 1 .038.052v5.5826a4.504 4.504 0 0 1-4.4945 4.4944zm-9.6607-4.1254a4.4708 4.4708 0 0 1-.5346-3.0137l.142.0852 4.783 2.7582a.7712.7712 0 0 0 .7806 0l5.8428-3.3685v2.3324a.0804.0804 0 0 1-.0332.0615L9.74 19.9502a4.4992 4.4992 0 0 1-6.1408-1.6464zM2.3408 7.8956a4.485 4.485 0 0 1 2.3655-1.9728V11.6a.7664.7664 0 0 0 .3879.6765l5.8144 3.3543-2.0201 1.1685a.0757.0757 0 0 1-.071 0l-4.8303-2.7865A4.504 4.504 0 0 1 2.3408 7.872zm16.5963 3.8558L13.1038 8.364 15.1192 7.2a.0757.0757 0 0 1 .071 0l4.8303 2.7913a4.4944 4.4944 0 0 1-.6765 8.1042v-5.6772a.79.79 0 0 0-.407-.667zm2.0107-3.0231l-.142-.0852-4.7735-2.7818a.7759.7759 0 0 0-.7854 0L9.409 9.2297V6.8974a.0662.0662 0 0 1 .0284-.0615l4.8303-2.7866a4.4992 4.4992 0 0 1 6.6802 4.66zM8.3065 12.863l-2.02-1.1638a.0804.0804 0 0 1-.038-.0567V6.0742a4.4992 4.4992 0 0 1 7.3757-3.4537l-.142.0805L8.704 5.459a.7948.7948 0 0 0-.3927.6813zm1.0976-2.3654l2.602-1.4998 2.6069 1.4998v2.9994l-2.5974 1.4997-2.6067-1.4997Z"/>`),
	"Gemini CLI": logo("0 0 24 24", `<defs><linearGradient id="g" x1="0" y1="1" x2="1" y2="0"><stop offset="0" stop-color="#4893fc"/><stop offset=".5" stop-color="#9177c7"/><stop offset="1" stop-color="#e25f6d"/></linearGradient></defs>`+
		`<path fill="url(#g)" d="M11.04 19.32Q12 21.51 12 24q0-2.49.93-4.68.96-2.19 2.58-3.81t3.81-2.55Q21.51 12 24 12q-2.49 0-4.68-.93a12.3 12.3 0 0 1-3.81-2.58 12.3 12.3 0 0 1-2.58-3.81Q12 2.49 12 0q0 2.49-.96 4.68-.93 2.19-2.55 3.81a12.3 12.3 0 0 1-3.81 2.58Q2.49 12 0 12q2.49 0 4.68.96 2.19.93 3.81 2.55t2.55 3.81"/>`),
	"Antigravity CLI": logo("0 0 24 24", `<defs><linearGradient id="g" x1="0" y1="0" x2="1" y2="1"><stop offset="0" stop-color="#ffe432"/><stop offset=".3" stop-color="#fc413d"/><stop offset=".62" stop-color="#3186ff"/><stop offset="1" stop-color="#00b95c"/></linearGradient></defs>`+
		`<path fill="url(#g)" d="M21.751 22.607c1.34 1.005 3.35.335 1.508-1.508C17.73 15.74 18.904 1 12.037 1 5.17 1 6.342 15.74.815 21.1c-2.01 2.009.167 2.511 1.507 1.506 5.192-3.517 4.857-9.714 9.715-9.714 4.857 0 4.522 6.197 9.714 9.715z"/>`),
	"CodeBuddy Code": logo("0 0 24 24", `<path fill-rule="evenodd" d="M18.777 1.647c.28-.02.536.114.972.51 1.018.926 2.437 2.828 3.318 4.452l.34.631.482.24.11.06v3.638a5.206 5.206 0 00-5.32-1.23c-.491.166-1.021.471-2.08 1.082l-6.09 3.516c-1.057.61-1.586.916-1.975 1.259a5.208 5.208 0 00-1.493 5.572c.165.49.471 1.02 1.082 2.08l.315.543h-3.26c-.685 0-1.34-.135-1.939-.377-.169-.956-.009-1.789.469-2.335.158-.18.164-.189.13-.493a11.846 11.846 0 01-.057-1.711l.02-.444-.667-1.18C2.1 15.622 1.445 14.078 1.192 12.9c-.133-.647-.125-.934.04-1.146.1-.128.427-.261.822-.334.994-.175 3.162-.017 5.575.41l.25.043.551-.487c.915-.81 1.522-1.264 2.641-1.962 1.167-.73 2.484-1.331 3.967-1.807l.476-.152.261-.688c.937-2.471 1.896-4.293 2.58-4.9.235-.21.25-.22.422-.23z"/>`+
		`<path d="M12.139 18.2a1.203 1.203 0 011.642.44l1.296 2.243a1.204 1.204 0 01-2.083 1.203l-1.296-2.243a1.203 1.203 0 01.44-1.644zM18.629 14.452a1.203 1.203 0 011.642.44l1.295 2.244a1.203 1.203 0 11-2.083 1.203l-1.295-2.243a1.203 1.203 0 01.44-1.644z"/>`),
	"OpenCode": logo("96 96 320 320", `<path d="M320 224V352H192V224H320Z" opacity=".45"/><path fill-rule="evenodd" d="M384 416H128V96H384V416ZM320 160H192V352H320V160Z"/>`),
	"Pi":       logo("0 0 560 560", `<path d="M420 280H280V140H0V0H420V280Z"/><path d="M560 560H420V280H560V560Z"/><path d="M140 560H0V140H140V280H280V420H140V560Z"/>`),
}
