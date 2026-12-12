package acquisition

import "net/http"

// PublicTransport verifies and dials resolved public addresses directly.
func PublicTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	t.DialContext = safeDialContext
	return t
}
