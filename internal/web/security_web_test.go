package web_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestSecurityHeadersOnEveryPage(t *testing.T) {
	ts := newTestServer(t)
	rec := ts.get(t, "/")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET / => %d", rec.Code)
	}

	csp := rec.Header().Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("falta Content-Security-Policy")
	}
	if strings.Contains(csp, "unsafe-eval") {
		t.Error("la CSP no debe permitir unsafe-eval")
	}
	if !strings.Contains(csp, "script-src 'self'") {
		t.Errorf("la CSP debe restringir scripts al propio origen: %q", csp)
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q", got)
	}
	if got := rec.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q", got)
	}
	if got := rec.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q", got)
	}
}

func TestLayoutHasNoInlineScripts(t *testing.T) {
	ts := newTestServer(t)
	body := ts.get(t, "/").Body.String()

	if !strings.Contains(body, "/static/theme.js") {
		t.Error("falta el script externo del tema")
	}
	// El único <script> permitido es el que carga archivos del propio origen.
	for _, chunk := range strings.Split(body, "<script")[1:] {
		head := chunk
		if i := strings.Index(head, ">"); i >= 0 {
			head = head[:i]
		}
		if !strings.Contains(head, "src=") {
			t.Errorf("script inline detectado: %q", strings.TrimSpace(head))
		}
	}
}
