package alexa

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/pem"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"testing"
	"time"
)

type testPKI struct {
	roots   *x509.CertPool
	chain   []byte
	key     *rsa.PrivateKey
	expired []byte
}

func newPKI(t *testing.T, san string) *testPKI {
	t.Helper()
	caKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "Test Root"}, NotBefore: time.Now().Add(-time.Hour),
		NotAfter: time.Now().Add(24 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	if err != nil {
		t.Fatal(err)
	}
	caCert, _ := x509.ParseCertificate(caDER)
	roots := x509.NewCertPool()
	roots.AddCert(caCert)
	leafKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	mk := func(nb, na time.Time) []byte {
		leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: san}, DNSNames: []string{san},
			NotBefore: nb, NotAfter: na, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
		der, err := x509.CreateCertificate(rand.Reader, leaf, caCert, &leafKey.PublicKey, caKey)
		if err != nil {
			t.Fatal(err)
		}
		return append(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: caDER})...)
	}
	return &testPKI{roots: roots, key: leafKey, chain: mk(time.Now().Add(-time.Hour), time.Now().Add(time.Hour)),
		expired: mk(time.Now().Add(-3*time.Hour), time.Now().Add(-2*time.Hour))}
}

func (p *testPKI) sign(body []byte) string {
	sum := sha256.Sum256(body)
	sig, _ := rsa.SignPKCS1v15(rand.Reader, p.key, crypto.SHA256, sum[:])
	return base64.StdEncoding.EncodeToString(sig)
}

const certURL = "https://s3.amazonaws.com/echo.api/echo-api-cert-13.pem"

func body(ts time.Time, app string) []byte {
	return []byte(fmt.Sprintf(`{"version":"1.0","context":{"System":{"application":{"applicationId":%q},"user":{"userId":"u1"}}},"request":{"type":"LaunchRequest","requestId":"r1","timestamp":%q,"locale":"en-GB"}}`,
		app, ts.UTC().Format(time.RFC3339)))
}

func TestVerify(t *testing.T) {
	p := newPKI(t, "echo-api.amazon.com")
	v := &Verifier{AppIDs: []string{"amzn1.ask.skill.test"}, Roots: p.roots, Fetch: func(u string) ([]byte, error) { return p.chain, nil }}
	good := body(time.Now(), "amzn1.ask.skill.test")
	h := http.Header{}
	h.Set("SignatureCertChainUrl", certURL)
	h.Set("Signature-256", p.sign(good))
	env, err := v.Verify(h, good)
	if err != nil {
		t.Fatalf("genuine request refused: %v", err)
	}
	if env.Request.Type != "LaunchRequest" || env.UserID() != "u1" {
		t.Fatalf("parsed wrongly: %+v", env)
	}

	// a changed body
	tampered := []byte(strings.Replace(string(good), "LaunchRequest", "IntentRequest", 1))
	if _, err := v.Verify(h, tampered); err == nil {
		t.Error("tampered body accepted")
	}
	// too old
	old := body(time.Now().Add(-151*time.Second), "amzn1.ask.skill.test")
	h2 := h.Clone()
	h2.Set("Signature-256", p.sign(old))
	if _, err := v.Verify(h2, old); err == nil || !strings.Contains(err.Error(), "old") {
		t.Errorf("old request: %v", err)
	}
	// another skill
	other := body(time.Now(), "amzn1.ask.skill.other")
	h3 := h.Clone()
	h3.Set("Signature-256", p.sign(other))
	if _, err := v.Verify(h3, other); err == nil {
		t.Error("request for another skill accepted")
	}
	// no signature
	h4 := h.Clone()
	h4.Del("Signature-256")
	if _, err := v.Verify(h4, good); err == nil {
		t.Error("unsigned request accepted")
	}
}

func TestVerifyCertificate(t *testing.T) {
	wrong := newPKI(t, "example.com")
	v := &Verifier{Roots: wrong.roots, Fetch: func(string) ([]byte, error) { return wrong.chain, nil }}
	b := body(time.Now(), "x")
	h := http.Header{}
	h.Set("SignatureCertChainUrl", certURL)
	h.Set("Signature-256", wrong.sign(b))
	if _, err := v.Verify(h, b); err == nil {
		t.Error("certificate without echo-api.amazon.com accepted")
	}

	p := newPKI(t, "echo-api.amazon.com")
	v = &Verifier{Roots: p.roots, Fetch: func(string) ([]byte, error) { return p.expired, nil }}
	h.Set("Signature-256", p.sign(b))
	if _, err := v.Verify(h, b); err == nil {
		t.Error("expired certificate accepted")
	}

	// a chain from a root the verifier does not trust
	v = &Verifier{Roots: wrong.roots, Fetch: func(string) ([]byte, error) { return p.chain, nil }}
	if _, err := v.Verify(h, b); err == nil {
		t.Error("untrusted chain accepted")
	}
}

func TestCertURL(t *testing.T) {
	ok := []string{
		"https://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com:443/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/echo.api/../echo.api/echo-api-cert.pem",
		"HTTPS://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"https://S3.AMAZONAWS.COM/echo.api/echo-api-cert.pem",
	}
	bad := []string{
		"http://s3.amazonaws.com/echo.api/echo-api-cert.pem",
		"https://notamazon.com/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/EcHo.aPi/echo-api-cert.pem",
		"https://s3.amazonaws.com/invalid.path/echo-api-cert.pem",
		"https://s3.amazonaws.com:563/echo.api/echo-api-cert.pem",
		"https://s3.amazonaws.com/echo.api/../evil/cert.pem",
	}
	for _, u := range ok {
		if err := checkCertURL(u); err != nil {
			t.Errorf("%s refused: %v", u, err)
		}
	}
	for _, u := range bad {
		if checkCertURL(u) == nil {
			t.Errorf("%s accepted", u)
		}
	}
}

func TestSlotID(t *testing.T) {
	var e Envelope
	raw := `{"request":{"type":"IntentRequest","intent":{"name":"PrayerTimeIntent","slots":{"prayer":{"name":"prayer","value":"magrib",
	"resolutions":{"resolutionsPerAuthority":[{"authority":"x","status":{"code":"ER_SUCCESS_MATCH"},"values":[{"value":{"name":"maghrib","id":"maghrib"}}]}]}}}}}}`
	if err := jsonUnmarshal([]byte(raw), &e); err != nil {
		t.Fatal(err)
	}
	if e.SlotID("prayer") != "maghrib" || e.Slot("prayer") != "magrib" || e.SlotID("city") != "" {
		t.Errorf("slots read wrongly: %q %q", e.SlotID("prayer"), e.Slot("prayer"))
	}
}
