package render

import (
	"fmt"
	"html/template"
)

// icons is the inline SVG icon set (24x24, stroke = currentColor).
var icons = map[string]string{
	"search":        `<circle cx="11" cy="11" r="7"/><path d="m16.5 16.5 4.5 4.5"/>`,
	"chevron-down":  `<path d="m6 9 6 6 6-6"/>`,
	"chevron-right": `<path d="m9 6 6 6-6 6"/>`,
	"chevron-left":  `<path d="m15 6-6 6 6 6"/>`,
	"arrow-right":   `<path d="M5 12h14"/><path d="m13 6 6 6-6 6"/>`,
	"arrow-up":      `<path d="M12 19V5"/><path d="m6 11 6-6 6 6"/>`,
	"arrow-down":    `<path d="M12 5v14"/><path d="m6 13 6 6 6-6"/>`,
	"external":      `<path d="M7 17 17 7"/><path d="M8 7h9v9"/>`,
	"menu":          `<path d="M4 7h16M4 12h16M4 17h16"/>`,
	"close":         `<path d="M6 6l12 12M18 6 6 18"/>`,
	"headset":       `<path d="M4 14v-2a8 8 0 0 1 16 0v2"/><rect x="3" y="13" width="4.5" height="7" rx="2"/><rect x="16.5" y="13" width="4.5" height="7" rx="2"/><path d="M20 20a3 3 0 0 1-3 2h-3"/>`,
	"whatsapp":      `<path d="M20.5 11.6a8.5 8.5 0 0 1-12.4 7.6L3.5 20.5l1.4-4.4a8.5 8.5 0 1 1 15.6-4.5Z"/><path d="M8.8 8.4c.3-.6 1.1-.5 1.3 0l.6 1.5c.1.3 0 .6-.2.8l-.6.5c.5 1.1 1.3 1.9 2.4 2.4l.5-.6c.2-.2.5-.3.8-.2l1.5.6c.5.2.6 1 .1 1.3-.9.6-2.2.7-3.4.1a8 8 0 0 1-3.1-3.1c-.6-1.2-.5-2.4.1-3.3Z"/>`,
	"bag":           `<path d="M5.5 8h13l1.2 12.5H4.3L5.5 8Z"/><path d="M9 8V6.5a3 3 0 0 1 6 0V8"/>`,
	"check":         `<path d="m5 12.5 4.5 4.5L19 7.5"/>`,
	"copy":          `<rect x="8" y="8" width="12" height="12" rx="2"/><path d="M16 8V6a2 2 0 0 0-2-2H6a2 2 0 0 0-2 2v8a2 2 0 0 0 2 2h2"/>`,
	"link":          `<path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1.2 1.2"/><path d="M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1.2-1.2"/>`,
	"instagram":     `<rect x="3.5" y="3.5" width="17" height="17" rx="5"/><circle cx="12" cy="12" r="4"/><circle cx="17.2" cy="6.8" r="1" fill="currentColor" stroke="none"/>`,
	"tiktok":        `<path d="M9 17.5V5.5l10-2v11.5"/><circle cx="6.5" cy="17.5" r="2.6"/><circle cx="16.5" cy="15" r="2.6"/>`,
	"mail":          `<rect x="3" y="5" width="18" height="14" rx="2"/><path d="m3.5 7 8.5 6 8.5-6"/>`,
	"pin":           `<path d="M12 21s7-5.6 7-11a7 7 0 1 0-14 0c0 5.4 7 11 7 11Z"/><circle cx="12" cy="10" r="2.6"/>`,
	"filter":        `<path d="M4 6h16M7 12h10M10 18h4"/>`,
	"shield":        `<path d="M12 3 4.5 6v5.5c0 4.6 3.2 7.9 7.5 9.5 4.3-1.6 7.5-4.9 7.5-9.5V6L12 3Z"/><path d="m9 12 2.2 2.2L15.2 10"/>`,
	"truck":         `<path d="M3 6h11v10H3z"/><path d="M14 9h4l3 3.5V16h-7z"/><circle cx="7" cy="17.5" r="1.8"/><circle cx="17" cy="17.5" r="1.8"/>`,
	"off":           `<path d="M18.5 5.5 5.5 18.5"/><circle cx="12" cy="12" r="9"/>`,
	"spark":         `<path d="m12 3 2.2 6.3L20.5 12l-6.3 2.2L12 21l-2.2-6.8L3.5 12l6.3-2.7L12 3Z"/>`,
	"scan":          `<path d="M4 8V5h3M17 5h3v3M20 16v3h-3M7 19H4v-3"/><path d="M4 12h16"/>`,
	"grid":          `<rect x="4" y="4" width="7" height="7" rx="1.5"/><rect x="13" y="4" width="7" height="7" rx="1.5"/><rect x="4" y="13" width="7" height="7" rx="1.5"/><rect x="13" y="13" width="7" height="7" rx="1.5"/>`,
	"package":       `<path d="M3.5 7.5 12 3l8.5 4.5v9L12 21l-8.5-4.5v-9Z"/><path d="M3.5 7.5 12 12l8.5-4.5M12 12v9"/>`,
	"chart":         `<path d="M4 20h16"/><path d="M7 20v-7M12 20V6M17 20v-10"/>`,
	"settings":      `<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.9 2.8l-.1-.1a1.7 1.7 0 0 0-1.9-.3 1.7 1.7 0 0 0-1 1.5V21a2 2 0 1 1-4 0v-.1a1.7 1.7 0 0 0-1.1-1.5 1.7 1.7 0 0 0-1.9.3l-.1.1a2 2 0 1 1-2.8-2.9l.1-.1a1.7 1.7 0 0 0 .3-1.9 1.7 1.7 0 0 0-1.5-1H3a2 2 0 1 1 0-4h.1a1.7 1.7 0 0 0 1.5-1.1 1.7 1.7 0 0 0-.3-1.9l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1a1.7 1.7 0 0 0 1.9.3h.1a1.7 1.7 0 0 0 1-1.5V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 1 1.5 1.7 1.7 0 0 0 1.9-.3l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1a1.7 1.7 0 0 0-.3 1.9v.1a1.7 1.7 0 0 0 1.5 1h.2a2 2 0 1 1 0 4h-.1a1.7 1.7 0 0 0-1.5 1Z"/>`,
	"logout":        `<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="m16 17 5-5-5-5"/><path d="M21 12H9"/>`,
	"plus":          `<path d="M12 5v14M5 12h14"/>`,
	"trash":         `<path d="M4 7h16M9 7V4h6v3M6.5 7l1 13h9l1-13M10 11v6M14 11v6"/>`,
	"pencil":        `<path d="M4 20h4L19 9l-4-4L4 16v4Z"/><path d="m13.5 6.5 4 4"/>`,
	"eye":           `<path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12Z"/><circle cx="12" cy="12" r="3"/>`,
	"eye-off":       `<path d="M3 3l18 18"/><path d="M10.6 5.7A9.7 9.7 0 0 1 12 5.5c6 0 9.5 6.5 9.5 6.5a16 16 0 0 1-3 3.8M6.2 7.4A16 16 0 0 0 2.5 12S6 18.5 12 18.5c1.2 0 2.3-.2 3.3-.6"/><path d="M9.9 9.9a3 3 0 0 0 4.2 4.2"/>`,
	"image":         `<rect x="3" y="4" width="18" height="16" rx="2"/><circle cx="8.5" cy="9.5" r="1.6"/><path d="m21 15-5-5L5 20"/>`,
	"upload":        `<path d="M12 16V4"/><path d="m7 9 5-5 5 5"/><path d="M4 20h16"/>`,
	"download":      `<path d="M12 4v12"/><path d="m7 11 5 5 5-5"/><path d="M4 20h16"/>`,
	"qr":            `<rect x="4" y="4" width="6" height="6" rx="1"/><rect x="14" y="4" width="6" height="6" rx="1"/><rect x="4" y="14" width="6" height="6" rx="1"/><path d="M14 14h2v2h-2zM18 14h2v2h-2zM14 18h2v2h-2zM18 18h2v2h-2z"/>`,
	"star":          `<path d="m12 3.5 2.6 5.4 5.9.8-4.3 4.1 1 5.9-5.2-2.8-5.2 2.8 1-5.9L3.5 9.7l5.9-.8L12 3.5Z"/>`,
	"alert":         `<path d="M12 3.5 2.5 20h19L12 3.5Z"/><path d="M12 10v4.5M12 17.2v.1"/>`,
	"info":          `<circle cx="12" cy="12" r="9"/><path d="M12 11v5M12 7.8v.1"/>`,
	"tag":           `<path d="M3.5 12.2V4h8.2l8.8 8.8-8.2 8.2-8.8-8.8Z"/><circle cx="8" cy="8" r="1.4"/>`,
	"clipboard":     `<rect x="6" y="4" width="12" height="17" rx="2"/><path d="M9.5 4V3h5v1M9 9h6M9 13h6M9 17h4"/>`,
	"refresh":       `<path d="M20 11a8 8 0 0 0-14.9-2.4L4 10"/><path d="M4 4v6h6"/><path d="M4 13a8 8 0 0 0 14.9 2.4L20 14"/><path d="M20 20v-6h-6"/>`,
}

// Icon renders an inline SVG icon as trusted HTML.
func Icon(name string, size int) template.HTML {
	if size <= 0 {
		size = 20
	}
	inner, ok := icons[name]
	if !ok {
		inner = ""
	}
	return template.HTML(fmt.Sprintf(`<svg class="icon" width="%d" height="%d" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false">%s</svg>`, size, size, inner))
}
