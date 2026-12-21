package server

import (
	"net/http"

	"openlitfass/backend/internal/site"
)

// permissionsPolicy is sent with every file of the site except embed.html.
const permissionsPolicy = "camera=(), microphone=(), geolocation=(self), payment=(), usb=()"

// embedPermissionsPolicy is sent with embed.html, which other websites show
// in iframes: no browser feature is allowed there.
const embedPermissionsPolicy = "camera=(), microphone=(), geolocation=(), payment=(), usb=()"

// securityHeaders sets the headers serve adds to every file of the site.
// frame-ancestors and X-Frame-Options only work as headers; with other
// hosting the operator sets them (see the docs). embed.html is made to be
// shown in iframes on any website (see site/embed.go), every other page only in
// frames of the site itself.
//
// The app may ask for the location for its "In der Nähe" filter, so
// geolocation is allowed for the site itself; the distances are calculated
// in the browser and the position is never sent. embed.html offers no such
// filter and runs inside other websites, so it keeps geolocation blocked.
func securityHeaders(w http.ResponseWriter, p, policy string) {
	h := w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
	if p == "/"+site.EmbedFile {
		h.Set("Permissions-Policy", embedPermissionsPolicy)
		h.Set("Content-Security-Policy", policy+"; frame-ancestors *")
		return
	}
	h.Set("Permissions-Policy", permissionsPolicy)
	h.Set("Content-Security-Policy", policy+"; frame-ancestors 'self'")
	h.Set("X-Frame-Options", "SAMEORIGIN")
}
