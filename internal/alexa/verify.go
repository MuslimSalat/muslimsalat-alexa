package alexa

import (
	"bytes"
	"crypto"
	"crypto/rsa"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"
)

func jsonUnmarshal(b []byte, v any) error {
	if len(b) == 0 {
		return errors.New("empty")
	}
	return json.Unmarshal(b, v)
}

// Verifier checks that a request really comes from Alexa, as the Alexa Skills Kit requires of a skill hosted
// on its own web service ("Manually verify that the request was sent by Alexa"):
//
//  1. The SignatureCertChainUrl is https://s3.amazonaws.com/echo.api/… (port 443 if given).
//  2. The certificate chain from that URL is valid now, chains to a trusted root, and the signing certificate
//     names echo-api.amazon.com.
//  3. The Signature-256 header (SHA-256 with RSA, base64) is the signature of the exact request body.
//  4. The request timestamp is within 150 seconds of now.
//  5. The request is for one of this service's skills (application id).
type Verifier struct {
	// AppIDs are the skill ids this endpoint answers. Empty accepts any (only for local tests).
	AppIDs []string
	// Roots are the trusted roots; nil means the system's.
	Roots *x509.CertPool
	// Fetch downloads a certificate chain; nil uses HTTP.
	Fetch func(url string) ([]byte, error)
	Now   func() time.Time

	mu    sync.Mutex
	certs map[string]*x509.Certificate // URL → verified signing certificate
}

// MaxSkew is how far a request's timestamp may be from now.
const MaxSkew = 150 * time.Second

// Verify checks the request's headers and body. It returns the parsed request when it is genuine.
func (v *Verifier) Verify(h http.Header, body []byte) (*Envelope, error) {
	certURL := h.Get("SignatureCertChainUrl")
	if certURL == "" {
		return nil, errors.New("no SignatureCertChainUrl")
	}
	if err := checkCertURL(certURL); err != nil {
		return nil, err
	}
	cert, err := v.cert(certURL)
	if err != nil {
		return nil, err
	}
	sig256, sig1 := h.Get("Signature-256"), h.Get("Signature")
	pub, ok := cert.PublicKey.(*rsa.PublicKey)
	if !ok {
		return nil, errors.New("the signing certificate has no RSA key")
	}
	switch {
	case sig256 != "":
		raw, err := base64.StdEncoding.DecodeString(sig256)
		if err != nil {
			return nil, errors.New("bad Signature-256")
		}
		sum := sha256.Sum256(body)
		if rsa.VerifyPKCS1v15(pub, crypto.SHA256, sum[:], raw) != nil {
			return nil, errors.New("the Signature-256 does not match the body")
		}
	case sig1 != "": // the older SHA-1 header, still sent alongside
		raw, err := base64.StdEncoding.DecodeString(sig1)
		if err != nil {
			return nil, errors.New("bad Signature")
		}
		sum := sha1.Sum(body)
		if rsa.VerifyPKCS1v15(pub, crypto.SHA1, sum[:], raw) != nil {
			return nil, errors.New("the Signature does not match the body")
		}
	default:
		return nil, errors.New("no signature")
	}

	var env Envelope
	if err := json.Unmarshal(body, &env); err != nil {
		return nil, errors.New("the request is not JSON")
	}
	ts, err := time.Parse(time.RFC3339, env.Request.Timestamp)
	if err != nil {
		return nil, errors.New("the request has no timestamp")
	}
	now := v.now()
	if d := now.Sub(ts); d > MaxSkew || d < -MaxSkew {
		return nil, fmt.Errorf("the request is %s old", d.Round(time.Second))
	}
	if len(v.AppIDs) > 0 {
		id := env.ApplicationID()
		found := false
		for _, a := range v.AppIDs {
			if a == id {
				found = true
			}
		}
		if !found {
			return nil, fmt.Errorf("the request is for another skill (%s)", id)
		}
	}
	return &env, nil
}

func (v *Verifier) now() time.Time {
	if v.Now != nil {
		return v.Now()
	}
	return time.Now()
}

func checkCertURL(raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("bad SignatureCertChainUrl")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return errors.New("the certificate URL is not https")
	}
	if !strings.EqualFold(u.Hostname(), "s3.amazonaws.com") {
		return errors.New("the certificate URL is not on s3.amazonaws.com")
	}
	if p := u.Port(); p != "" && p != "443" {
		return errors.New("the certificate URL has another port")
	}
	if !strings.HasPrefix(path.Clean(u.Path), "/echo.api/") {
		return errors.New("the certificate URL is not under /echo.api/")
	}
	return nil
}

func (v *Verifier) cert(u string) (*x509.Certificate, error) {
	now := v.now()
	v.mu.Lock()
	c, ok := v.certs[u]
	v.mu.Unlock()
	if ok && now.After(c.NotBefore) && now.Before(c.NotAfter) {
		return c, nil
	}
	fetch := v.Fetch
	if fetch == nil {
		fetch = httpFetch
	}
	pemBytes, err := fetch(u)
	if err != nil {
		return nil, fmt.Errorf("the certificate chain could not be fetched: %w", err)
	}
	var chain []*x509.Certificate
	for rest := pemBytes; ; {
		var blk *pem.Block
		blk, rest = pem.Decode(rest)
		if blk == nil {
			break
		}
		if blk.Type != "CERTIFICATE" {
			continue
		}
		cert, err := x509.ParseCertificate(blk.Bytes)
		if err != nil {
			return nil, errors.New("a certificate in the chain is unreadable")
		}
		chain = append(chain, cert)
	}
	if len(chain) == 0 {
		return nil, errors.New("the certificate chain is empty")
	}
	leaf := chain[0]
	inter := x509.NewCertPool()
	for _, c := range chain[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{
		DNSName:       "echo-api.amazon.com",
		Roots:         v.Roots,
		Intermediates: inter,
		CurrentTime:   now,
		KeyUsages:     []x509.ExtKeyUsage{x509.ExtKeyUsageAny},
	}); err != nil {
		return nil, fmt.Errorf("the certificate chain is not valid: %w", err)
	}
	v.mu.Lock()
	if v.certs == nil || len(v.certs) > 100 {
		v.certs = map[string]*x509.Certificate{}
	}
	v.certs[u] = leaf
	v.mu.Unlock()
	return leaf, nil
}

var certClient = &http.Client{Timeout: 5 * time.Second}

func httpFetch(u string) ([]byte, error) {
	resp, err := certClient.Get(u)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return nil, err
	}
	return bytes.TrimSpace(b), nil
}
