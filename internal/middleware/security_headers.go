package middleware

import "net/http"

// SecurityHeaders adds the response headers that tell a browser to be stricter with this
// site. They are set before the rest of the chain runs so that every response carries them,
// error responses included.
//
//   - nosniff: the browser must trust the Content-Type we send and not guess a type from the
//     content, which could turn an uploaded or reflected text into a script.
//   - frame-ancestors 'none': no other site may show this one inside a frame, which stops
//     clickjacking (an invisible copy of the page under a decoy button).
//   - no-referrer: following a link out of the app does not tell the other site which page
//     of the app you came from.
//
// There is deliberately no full Content-Security-Policy: the frontend loads Plotly from a CDN
// and Alpine evaluates expressions in the page, so a strict policy would need testing against
// both for little gain on a private, single-user app.
func SecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "frame-ancestors 'none'")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}
