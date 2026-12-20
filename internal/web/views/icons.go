package views

import (
	"context"
	"io"
	"strconv"

	"github.com/a-h/templ"
)

// iconPaths is the inner SVG markup of each line icon, on a 24×24 grid with
// a 1.75 stroke in currentColor. They are drawn for CBMS, not taken from an
// icon set. Constant strings only: Icon writes them raw.
var iconPaths = map[string]string{
	"home":      `<path d="M3 11.5 12 4l9 7.5"/><path d="M5.5 10v10h13V10"/><path d="M10 20v-5h4v5"/>`,
	"dashboard": `<path d="M3 20.5h18"/><path d="M6 17v-5"/><path d="M10.5 17V7"/><path d="M15 17v-8"/><path d="M19.5 17v-3"/>`,
	"users":     `<circle cx="9" cy="8" r="3.25"/><path d="M3 20c0-3.3 2.7-6 6-6s6 2.7 6 6"/><circle cx="17" cy="9" r="2.25"/><path d="M16.5 14c2.6.3 4.5 2.6 4.5 5.5"/>`,
	"receipt":   `<path d="M6 3h12v18l-3-2-3 2-3-2-3 2z"/><path d="M9 8h6"/><path d="M9 12h6"/>`,
	"trend":     `<path d="m3 17 6-6 4 4 8-8"/><path d="M15 7h6v6"/>`,
	"bell":      `<path d="M6 16v-5a6 6 0 1 1 12 0v5l2 2H4z"/><path d="M10 20.5a2 2 0 0 0 4 0"/>`,
	"hardhat":   `<path d="M4 16a8 8 0 0 1 16 0"/><path d="M2.5 16h19v3h-19z"/><path d="M10 8.5V5h4v3.5"/>`,
	"layers":    `<path d="m12 3 9 5-9 5-9-5z"/><path d="m3 13 9 5 9-5"/>`,
	"list":      `<path d="M8.5 6H21"/><path d="M8.5 12H21"/><path d="M8.5 18H21"/><path d="M3.5 6h.01"/><path d="M3.5 12h.01"/><path d="M3.5 18h.01"/>`,
	"map":       `<path d="M9 4 3 6v14l6-2 6 2 6-2V4l-6 2z"/><path d="M9 4v14"/><path d="M15 6v14"/>`,
	"file":      `<path d="M6 3h8l4 4v14H6z"/><path d="M14 3v4h4"/><path d="M9 13h6"/><path d="M9 17h6"/>`,
	"clipboard": `<path d="M9 3.5h6v3H9z"/><path d="M7 5H5v16h14V5h-2"/><path d="m9 13 2 2 4-4.5"/>`,
	"wallet":    `<path d="M3 7.5h16a2 2 0 0 1 2 2v8.5a2 2 0 0 1-2 2H3z"/><path d="M3 7.5 15.5 4v3.5"/><path d="M16.5 14h.01"/>`,
	"truck":     `<path d="M2 6h11v10H2z"/><path d="M13 9h4l4 4v3h-8"/><circle cx="6" cy="17.5" r="1.75"/><circle cx="17" cy="17.5" r="1.75"/>`,
	"clock":     `<circle cx="12" cy="12" r="9"/><path d="M12 7v5l3.5 2"/>`,
	"sliders":   `<path d="M4 6h9"/><path d="M17 6h3"/><path d="M4 12h3"/><path d="M11 12h9"/><path d="M4 18h11"/><path d="M19 18h1"/><circle cx="15" cy="6" r="2"/><circle cx="9" cy="12" r="2"/><circle cx="17" cy="18" r="2"/>`,
	"folder":    `<path d="M3 6.5A1.5 1.5 0 0 1 4.5 5H9l2 2h8.5A1.5 1.5 0 0 1 21 8.5v9a1.5 1.5 0 0 1-1.5 1.5h-15A1.5 1.5 0 0 1 3 17.5z"/>`,
	"grid":      `<path d="M3.5 3.5h7v7h-7z"/><path d="M13.5 3.5h7v7h-7z"/><path d="M3.5 13.5h7v7h-7z"/><path d="M13.5 13.5h7v7h-7z"/>`,
	"logout":    `<path d="M9.5 4H5v16h4.5"/><path d="m15.5 8 4 4-4 4"/><path d="M19.5 12H10"/>`,
	"download":  `<path d="M12 4v11"/><path d="m7 10.5 5 5 5-5"/><path d="M5 20h14"/>`,
	"table":     `<path d="M3 5h18v14H3z"/><path d="M3 10h18"/><path d="M3 15h18"/><path d="M9 5v14"/>`,
	"mail":      `<path d="M3 6h18v12H3z"/><path d="m3 7 9 6 9-6"/>`,
	"lock":      `<path d="M5.5 11h13v9.5h-13z"/><path d="M8 11V8a4 4 0 0 1 8 0v3"/>`,
	"eye":       `<path d="M2 12s3.6-7 10-7 10 7 10 7-3.6 7-10 7S2 12 2 12z"/><circle cx="12" cy="12" r="3"/>`,
	"pin":       `<path d="M12 21s-7-6.2-7-11a7 7 0 0 1 14 0c0 4.8-7 11-7 11z"/><circle cx="12" cy="10" r="2.5"/>`,
	"warning":   `<path d="M12 3.5 22 20.5H2z"/><path d="M12 10v4.5"/><path d="M12 17.5h.01"/>`,
	"up":        `<path d="M7 17 17 7"/><path d="M9 7h8v8"/>`,
	"down":      `<path d="m7 7 10 10"/><path d="M17 9v8H9"/>`,
	"check":     `<circle cx="12" cy="12" r="9"/><path d="m8 12.5 3 3 5-6"/>`,
	"shield":    `<path d="m12 3 8 3v6c0 5-3.5 8-8 9-4.5-1-8-4-8-9V6z"/><path d="m9 12 2 2 4-4.5"/>`,
	"phone":     `<path d="M7.5 2.5h9v19h-9z"/><path d="M11 18.5h2"/>`,
	"rupee":     `<path d="M6.5 4h11"/><path d="M6.5 8.5h11"/><path d="M9 4c3.6 0 5.5 1.8 5.5 4.5S12.6 13 9 13H7l8 7.5"/>`,
	"arrow":     `<path d="M5 12h14"/><path d="m13 6 6 6-6 6"/>`,
	"chevron":   `<path d="m9 6 6 6-6 6"/>`,
	"back":      `<path d="m15 6-6 6 6 6"/>`,
	"building":  `<path d="M4 21V5.5L12 3v18"/><path d="M12 8.5 20 10v11"/><path d="M2.5 21h19"/><path d="M7.5 8h1"/><path d="M7.5 12h1"/><path d="M7.5 16h1"/><path d="M15.5 13h1"/><path d="M15.5 17h1"/>`,
}

// Icon draws a named line icon. class sets its size and colour, e.g. "size-5 text-slate-400".
func Icon(name, class string) templ.Component {
	return templ.ComponentFunc(func(_ context.Context, w io.Writer) error {
		inner, ok := iconPaths[name]
		if !ok {
			return nil
		}
		_, err := io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.75" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" class="`+templ.EscapeString(class)+`">`+inner+`</svg>`)
		return err
	})
}

func itoa(n int) string { return strconv.Itoa(n) }
