// Package identity kezeli a hordozható, fiók nélküli peer-identitást és a TLS tanúsítványt.
package identity

import (
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"strings"
	"time"
)

var identityOID = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 57264, 1, 1}

// Identity egy hordozható peer titkos kulcsait és tanúsítványát tartalmazza.
type Identity struct {
	EdPriv  ed25519.PrivateKey
	EdPub   ed25519.PublicKey
	XPriv   []byte
	XPub    []byte
	ID      string
	PubB64  string
	Cert    tls.Certificate
	CertDER []byte
}

type stored struct {
	EdSeed  string `json:"ed_seed"`
	XSecret string `json:"x_secret"`
}

// LoadOrCreate betölti vagy létrehozza a stabil identitást az adatmappában.
func LoadOrCreate(path string) (*Identity, error) {
	var s stored
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s); err != nil {
			return nil, fmt.Errorf("érvénytelen identity.json: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	var edSeed, xSeed []byte
	if s.EdSeed != "" && s.XSecret != "" {
		var err error
		edSeed, err = base64.StdEncoding.DecodeString(s.EdSeed)
		if err != nil || len(edSeed) != ed25519.SeedSize {
			return nil, errors.New("érvénytelen ed25519 seed")
		}
		xSeed, err = base64.StdEncoding.DecodeString(s.XSecret)
		if err != nil || len(xSeed) != 32 {
			return nil, errors.New("érvénytelen x25519 kulcs")
		}
	} else {
		edSeed = make([]byte, ed25519.SeedSize)
		xSeed = make([]byte, 32)
		if _, err := rand.Read(edSeed); err != nil {
			return nil, err
		}
		if _, err := rand.Read(xSeed); err != nil {
			return nil, err
		}
		s = stored{
			EdSeed:  base64.StdEncoding.EncodeToString(edSeed),
			XSecret: base64.StdEncoding.EncodeToString(xSeed),
		}
		b, _ := json.MarshalIndent(s, "", "  ")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(path, b, 0o600); err != nil {
			return nil, err
		}
	}
	return newIdentity(edSeed, xSeed)
}

func newIdentity(edSeed, xSeed []byte) (*Identity, error) {
	priv := ed25519.NewKeyFromSeed(edSeed)
	pub := priv.Public().(ed25519.PublicKey)
	sum := sha256.Sum256(pub)
	ident := &Identity{
		EdPriv: priv,
		EdPub:  pub,
		ID:     hex.EncodeToString(sum[:])[:32],
		PubB64: base64.StdEncoding.EncodeToString(pub),
	}
	xp, err := ecdh.X25519().NewPrivateKey(xSeed)
	if err != nil {
		return nil, err
	}
	ident.XPriv = xp.Bytes()
	ident.XPub = xp.PublicKey().Bytes()
	if err := ident.makeCert(); err != nil {
		return nil, err
	}
	return ident, nil
}

func (i *Identity) makeCert() error {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return err
	}
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		return err
	}
	sig := ed25519.Sign(i.EdPriv, spki)
	ext := []byte(base64.StdEncoding.EncodeToString(i.EdPub) + ":" + base64.StdEncoding.EncodeToString(sig))
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if err != nil {
		return err
	}
	tmpl := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "PathForge " + i.ID, Organization: []string{"PathForge Portable"}},
		NotBefore:             time.Now().Add(-24 * time.Hour),
		NotAfter:              time.Now().AddDate(10, 0, 0),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth, x509.ExtKeyUsageClientAuth},
		BasicConstraintsValid: true,
		DNSNames:              []string{"pathforge.local"},
		ExtraExtensions: []pkix.Extension{{
			Id:       identityOID,
			Critical: false,
			Value:    ext,
		}},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return err
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return err
	}
	i.Cert = cert
	i.CertDER = der
	return nil
}

// Sign aláírja az üzenetet az ed25519 identitással.
func (i *Identity) Sign(msg []byte) []byte { return ed25519.Sign(i.EdPriv, msg) }

// VerifyPub ellenőrzi egy idegen publikus kulcs aláírását.
func VerifyPub(pubB64 string, msg, sig []byte) (string, error) {
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", errors.New("érvénytelen nyilvános kulcs")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), msg, sig) {
		return "", errors.New("érvénytelen aláírás")
	}
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])[:32], nil
}

// IDForPub számítja ki a peer azonosítót a publikus kulcsból.
func IDForPub(pubB64 string) (string, error) {
	pub, err := base64.StdEncoding.DecodeString(pubB64)
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", errors.New("érvénytelen nyilvános kulcs")
	}
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])[:32], nil
}

// ParseCertificate a TLS tanúsítványból kinyeri és ellenőrzi a peer identitást.
func ParseCertificate(der []byte) (string, string, error) {
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		return "", "", err
	}
	if time.Now().Before(cert.NotBefore) || time.Now().After(cert.NotAfter) {
		return "", "", errors.New("a tanúsítvány lejárt vagy még nem érvényes")
	}
	var ext *pkix.Extension
	for idx := range cert.Extensions {
		if cert.Extensions[idx].Id.Equal(identityOID) {
			ext = &cert.Extensions[idx]
			break
		}
	}
	if ext == nil {
		return "", "", errors.New("hiányzó PathForge identitás kiterjesztés")
	}
	parts := strings.Split(string(ext.Value), ":")
	if len(parts) != 2 {
		return "", "", errors.New("érvénytelen identitás kiterjesztés")
	}
	pub, err := base64.StdEncoding.DecodeString(parts[0])
	if err != nil || len(pub) != ed25519.PublicKeySize {
		return "", "", errors.New("érvénytelen publikus kulcs a tanúsítványban")
	}
	sig, err := base64.StdEncoding.DecodeString(parts[1])
	if err != nil {
		return "", "", errors.New("érvénytelen aláírás a tanúsítványban")
	}
	if !ed25519.Verify(ed25519.PublicKey(pub), cert.RawSubjectPublicKeyInfo, sig) {
		return "", "", errors.New("a tanúsítvány identitás-aláírása érvénytelen")
	}
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])[:32], parts[0], nil
}

// TLSConfig létrehozza a kölcsönös tanúsítványos, önaláírt TLS 1.3 konfigurációt.
func (i *Identity) TLSConfig(server bool) *tls.Config {
	cfg := &tls.Config{
		Certificates:       []tls.Certificate{i.Cert},
		MinVersion:         tls.VersionTLS13,
		InsecureSkipVerify: true,
		NextProtos:         []string{"pathforge/1", "h3"},
		VerifyPeerCertificate: func(rawCerts [][]byte, _ [][]*x509.Certificate) error {
			if len(rawCerts) == 0 {
				return errors.New("a peer nem küldött tanúsítványt")
			}
			_, _, err := ParseCertificate(rawCerts[0])
			return err
		},
	}
	if server {
		cfg.ClientAuth = tls.RequireAnyClientCert
	}
	return cfg
}

// PeerFromConn a kézfogás után kiolvassa a peer azonosítóját.
func PeerFromConn(state tls.ConnectionState) (string, string, error) {
	if len(state.PeerCertificates) == 0 {
		return "", "", errors.New("nincs peer tanúsítvány")
	}
	return ParseCertificate(state.PeerCertificates[0].Raw)
}
