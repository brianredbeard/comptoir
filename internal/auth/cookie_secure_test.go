package auth

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

// TM-026: outside dev mode, session cookies must carry Secure even when the
// request appears to arrive over plain HTTP (which is client-influenceable via
// X-Forwarded-Proto).
func TestSetSecureCookies_ForcesSecureAttribute(t *testing.T) {
	t.Cleanup(func() { SetSecureCookies(false) })

	plainReq := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)

	SetSecureCookies(false)
	rr := httptest.NewRecorder()
	SetSessionCookie(rr, plainReq, "sid")
	if got := rr.Result().Cookies()[0].Secure; got {
		t.Fatalf("dev mode over HTTP should not set Secure, got Secure=%v", got)
	}

	SetSecureCookies(true)
	rr = httptest.NewRecorder()
	SetSessionCookie(rr, plainReq, "sid")
	if got := rr.Result().Cookies()[0].Secure; !got {
		t.Fatalf("non-dev mode must force Secure even over HTTP, got Secure=%v", got)
	}
}

func TestCookieSecure_HTTPSAlwaysSecure(t *testing.T) {
	t.Cleanup(func() { SetSecureCookies(false) })
	SetSecureCookies(false)

	httpsReq := httptest.NewRequest(http.MethodGet, "https://example.com/", nil)
	if !cookieSecure(httpsReq) {
		t.Fatal("HTTPS request should always be treated as secure")
	}

	xfpReq := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	xfpReq.Header.Set("X-Forwarded-Proto", "https")
	if !cookieSecure(xfpReq) {
		t.Fatal("X-Forwarded-Proto=https should be treated as secure")
	}
}
