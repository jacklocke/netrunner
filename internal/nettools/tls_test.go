package nettools

import (
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestExplainVerify(t *testing.T) {
	now := time.Now()
	cert := func(cn, issuer string, from, to time.Duration) *x509.Certificate {
		return &x509.Certificate{
			Subject: pkix.Name{CommonName: cn}, Issuer: pkix.Name{CommonName: issuer},
			NotBefore: now.Add(from), NotAfter: now.Add(to),
		}
	}
	ok := func(cn, issuer string) *x509.Certificate { return cert(cn, issuer, -time.Hour, time.Hour) }
	unknown := x509.UnknownAuthorityError{}
	expired := x509.CertificateInvalidError{Reason: x509.Expired}
	tests := []struct {
		name  string
		err   error
		leaf  *x509.Certificate
		chain int
		want  string
	}{
		{"traefik", unknown, ok(traefikDefaultCN, traefikDefaultCN), 1, "predefinito di Traefik"},
		{"autofirmato", unknown, ok("a.test", "a.test"), 1, "autofirmato"},
		{"intermedio mancante", unknown, ok("a.test", "R12"), 1, "certificato intermedio"},
		{"autorità privata", unknown, ok("a.test", "CA interna"), 2, "autorità privata"},
		{"scaduto", expired, cert("a.test", "R12", -2*time.Hour, -time.Hour), 2, "è scaduto il"},
		{"futuro", expired, cert("a.test", "R12", time.Hour, 2*time.Hour), 2, "non è ancora valido"},
		{"catena scaduta", expired, ok("a.test", "R12"), 2, "della catena"},
		{"nome diverso", x509.HostnameError{Certificate: ok("b.test", "R12"), Host: "a.test"}, ok("b.test", "R12"), 2, "ma per b.test"},
		{"altro", errors.New("errore ignoto"), ok("a.test", "R12"), 2, "errore ignoto"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := explainVerify(tt.err, tt.leaf, tt.chain, "a.test"); !strings.Contains(got, tt.want) {
				t.Errorf("explainVerify = %q, atteso %q", got, tt.want)
			}
		})
	}
}
