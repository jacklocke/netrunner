package nettools

import (
	"context"
	"crypto/ecdsa"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"
)

// TLSBrief è il riassunto TLS mostrato nella scansione delle porte.
type TLSBrief struct {
	Version     string    `json:"version"`
	KeyExchange string    `json:"keyExchange"`
	PQ          bool      `json:"pq"` // scambio di chiavi post-quantum (ML-KEM)
	Subject     string    `json:"subject"`
	Issuer      string    `json:"issuer"`
	NotAfter    time.Time `json:"notAfter"`
}

// CertInfo descrive un certificato della catena.
type CertInfo struct {
	Subject    string    `json:"subject"`
	Issuer     string    `json:"issuer"`
	SANs       []string  `json:"sans,omitempty"`
	NotBefore  time.Time `json:"notBefore"`
	NotAfter   time.Time `json:"notAfter"`
	DaysLeft   int       `json:"daysLeft"`
	Key        string    `json:"key"`       // es. "ECDSA P-256", "RSA 2048", "ML-DSA"
	Signature  string    `json:"signature"` // algoritmo con cui è firmato, es. "ECDSA-SHA384"
	PQ         bool      `json:"pq"`        // chiave o firma post-quantum (ML-DSA)
	SelfSigned bool      `json:"selfSigned"`
	SHA256     string    `json:"sha256"`
}

// TLSReport è il risultato completo del controllo di un certificato (N5).
type TLSReport struct {
	Host        string     `json:"host"`
	Port        int        `json:"port"`
	IP          string     `json:"ip"`
	Version     string     `json:"version"`
	Cipher      string     `json:"cipher"`
	KeyExchange string     `json:"keyExchange"`
	KexPQ       bool       `json:"kexPQ"`
	ALPN        string     `json:"alpn,omitempty"`
	Chain       []CertInfo `json:"chain"`
	Valid       bool       `json:"valid"`
	VerifyError string     `json:"verifyError,omitempty"`
	CertPQ      bool       `json:"certPQ"`
	PQ          []string   `json:"pq"` // spiegazione del livello post-quantum
	Warnings    []string   `json:"warnings,omitempty"`
}

// inspectConfig serve a ISPEZIONARE il server, non a fidarsene: accetta anche
// certificati non validi (la validità la controlla verify) e versioni vecchie,
// per poterle segnalare.
func inspectConfig(host string) *tls.Config {
	cfg := &tls.Config{
		InsecureSkipVerify: true, //nolint:gosec // solo ispezione: nessun dato viene inviato al server
		MinVersion:         tls.VersionTLS10,
		NextProtos:         []string{"h2", "http/1.1"},
	}
	if _, err := netip.ParseAddr(host); err != nil {
		cfg.ServerName = host
	}
	return cfg
}

// mlkem1024 è tls.MLKEM1024 (Go 1.27+): il valore è fisso nel registro IANA.
const mlkem1024 tls.CurveID = 514

// isPQGroup riporta se lo scambio di chiavi usa ML-KEM (da solo o ibrido).
func isPQGroup(id tls.CurveID) bool {
	switch id {
	case tls.X25519MLKEM768, tls.SecP256r1MLKEM768, tls.SecP384r1MLKEM1024, mlkem1024:
		return true
	}
	return false
}

func kexName(st tls.ConnectionState) string {
	if st.CurveID == 0 {
		if st.Version < tls.VersionTLS13 {
			return "RSA o non rilevato (TLS " + strings.TrimPrefix(tls.VersionName(st.Version), "TLS ") + ")"
		}
		return "non rilevato"
	}
	return st.CurveID.String()
}

func brief(st tls.ConnectionState) *TLSBrief {
	b := &TLSBrief{Version: tls.VersionName(st.Version), KeyExchange: kexName(st), PQ: isPQGroup(st.CurveID)}
	if len(st.PeerCertificates) > 0 {
		c := st.PeerCertificates[0]
		b.Subject, b.Issuer, b.NotAfter = certName(c.Subject.CommonName, c.DNSNames), c.Issuer.CommonName, c.NotAfter
	}
	return b
}

func certName(cn string, sans []string) string {
	if cn != "" {
		return cn
	}
	if len(sans) > 0 {
		return sans[0]
	}
	return "(senza nome)"
}

func keyDesc(c *x509.Certificate) string {
	switch k := c.PublicKey.(type) {
	case *rsa.PublicKey:
		return "RSA " + strconv.Itoa(k.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA " + k.Curve.Params().Name
	}
	return c.PublicKeyAlgorithm.String()
}

// isPQCert riporta se il certificato usa ML-DSA (chiave o firma). Il
// confronto è per nome: le costanti x509.MLDSA* esistono solo da Go 1.27, e
// con versioni precedenti questi certificati non vengono comunque decodificati.
func isPQCert(c *x509.Certificate) bool {
	return strings.HasPrefix(c.PublicKeyAlgorithm.String(), "ML-DSA") ||
		strings.HasPrefix(c.SignatureAlgorithm.String(), "ML-DSA")
}

// traefikDefaultCN è il nome del certificato di ripiego che Traefik genera da sé.
const traefikDefaultCN = "TRAEFIK DEFAULT CERT"

// explainVerify traduce l'errore di verifica in un messaggio che dice che cosa
// non va e dove guardare. Gli errori non riconosciuti restano com'erano.
func explainVerify(err error, leaf *x509.Certificate, chainLen int, host string) string {
	if leaf.Subject.CommonName == traefikDefaultCN {
		return "il server presenta il certificato predefinito di Traefik, quindi Traefik non ha un certificato per " + host +
			". Controlla che esista un router HTTPS per questo host, che usi il certresolver giusto e che nei log non ci siano errori ACME (Let's Encrypt)"
	}
	var invalid x509.CertificateInvalidError
	if errors.As(err, &invalid) && invalid.Reason == x509.Expired {
		if time.Now().Before(leaf.NotBefore) {
			return "il certificato non è ancora valido (lo sarà dal " + leaf.NotBefore.Local().Format("02/01/2006 15:04") + "): controlla anche l'orologio di questo PC"
		}
		if time.Now().After(leaf.NotAfter) {
			return "il certificato è scaduto il " + leaf.NotAfter.Local().Format("02/01/2006 15:04")
		}
		return "un certificato della catena è scaduto o non ancora valido"
	}
	var name x509.HostnameError
	if errors.As(err, &name) {
		return "il certificato non è stato emesso per " + host + ", ma per " + certName(leaf.Subject.CommonName, leaf.DNSNames)
	}
	var unknown x509.UnknownAuthorityError
	if errors.As(err, &unknown) {
		switch {
		case leaf.Subject.String() == leaf.Issuer.String():
			return "il certificato è autofirmato, non emesso da un'autorità riconosciuta"
		case chainLen == 1:
			return fmt.Sprintf("l'autorità che lo ha emesso (%q) non è riconosciuta da questo PC. Il server invia solo il proprio certificato: se l'autorità è pubblica, probabilmente manca il certificato intermedio (va configurata la catena completa, es. fullchain.pem)", leaf.Issuer.CommonName)
		}
		return fmt.Sprintf("l'autorità che lo ha emesso (%q) non è riconosciuta da questo PC: può essere un'autorità privata o di test", leaf.Issuer.CommonName)
	}
	return err.Error()
}

// InspectTLS si collega a host:port e analizza la connessione TLS e la catena
// dei certificati: validità, scadenza, nomi, algoritmi e livello post-quantum.
func InspectTLS(ctx context.Context, host string, port int) (*TLSReport, error) {
	ip, err := Resolve(ctx, host)
	if err != nil {
		return nil, err
	}
	addr := net.JoinHostPort(ip.String(), strconv.Itoa(port))
	c, err := dialProbe(ctx, addr)
	if err != nil {
		return nil, fmt.Errorf("connessione a %s non riuscita: %w", addr, err)
	}
	tc := tls.Client(c, inspectConfig(host))
	defer tc.Close()
	if err := tc.HandshakeContext(ctx); err != nil {
		return nil, fmt.Errorf("handshake TLS non riuscito (il servizio su questa porta usa TLS?): %w", err)
	}
	st := tc.ConnectionState()
	rep := &TLSReport{
		Host: host, Port: port, IP: ip.String(),
		Version: tls.VersionName(st.Version), Cipher: tls.CipherSuiteName(st.CipherSuite),
		KeyExchange: kexName(st), KexPQ: isPQGroup(st.CurveID), ALPN: st.NegotiatedProtocol,
	}
	now := time.Now()
	for _, cert := range st.PeerCertificates {
		sum := sha256.Sum256(cert.Raw)
		ci := CertInfo{
			Subject: certName(cert.Subject.CommonName, cert.DNSNames), Issuer: cert.Issuer.CommonName,
			NotBefore: cert.NotBefore, NotAfter: cert.NotAfter,
			DaysLeft: int(cert.NotAfter.Sub(now).Hours() / 24),
			Key:      keyDesc(cert), Signature: cert.SignatureAlgorithm.String(),
			PQ: isPQCert(cert), SelfSigned: cert.Subject.String() == cert.Issuer.String(),
			SHA256: strings.ToUpper(hex.EncodeToString(sum[:])),
		}
		ci.SANs = append(ci.SANs, cert.DNSNames...)
		for _, a := range cert.IPAddresses {
			ci.SANs = append(ci.SANs, a.String())
		}
		rep.Chain = append(rep.Chain, ci)
	}
	if len(st.PeerCertificates) == 0 {
		return nil, errors.New("il server non ha presentato certificati")
	}
	leaf := st.PeerCertificates[0]
	inter := x509.NewCertPool()
	for _, c := range st.PeerCertificates[1:] {
		inter.AddCert(c)
	}
	if _, err := leaf.Verify(x509.VerifyOptions{DNSName: host, Intermediates: inter}); err != nil {
		rep.VerifyError = explainVerify(err, leaf, len(st.PeerCertificates), host)
	} else {
		rep.Valid = true
	}
	rep.CertPQ = isPQCert(leaf)

	// Avvisi.
	switch d := rep.Chain[0].DaysLeft; {
	case d < 0:
		rep.Warnings = append(rep.Warnings, "Certificato SCADUTO")
	case d < 15:
		rep.Warnings = append(rep.Warnings, fmt.Sprintf("Il certificato scade tra %d giorni", d))
	}
	if st.Version < tls.VersionTLS12 {
		rep.Warnings = append(rep.Warnings, rep.Version+" è obsoleto: andrebbe disattivato")
	}
	if k, ok := leaf.PublicKey.(*rsa.PublicKey); ok && k.N.BitLen() < 2048 {
		rep.Warnings = append(rep.Warnings, "Chiave RSA sotto i 2048 bit")
	}

	// Post-quantum: due aspetti distinti.
	if rep.KexPQ {
		rep.PQ = append(rep.PQ, "Scambio di chiavi: post-quantum ("+rep.KeyExchange+"). Il traffico registrato oggi resta protetto anche da un futuro computer quantistico.")
	} else {
		rep.PQ = append(rep.PQ, "Scambio di chiavi: classico ("+rep.KeyExchange+"). Il traffico registrato oggi potrebbe essere decifrato in futuro con un computer quantistico (\"harvest now, decrypt later\"). Si risolve aggiornando il server: OpenSSL 3.5+, nginx/Apache recenti, Caddy e Cloudflare offrono già X25519MLKEM768.")
	}
	if rep.CertPQ {
		rep.PQ = append(rep.PQ, "Certificato: firmato con algoritmi post-quantum ("+rep.Chain[0].Signature+").")
	} else {
		rep.PQ = append(rep.PQ, "Certificato: firma classica ("+rep.Chain[0].Key+", "+rep.Chain[0].Signature+"). È normale: le autorità di certificazione pubbliche non rilasciano ancora certificati ML-DSA. Il rischio riguarda falsificazioni future, non la riservatezza dei dati di oggi.")
	}
	return rep, nil
}
