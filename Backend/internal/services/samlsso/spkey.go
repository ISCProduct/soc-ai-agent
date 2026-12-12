package samlsso

import (
	"crypto"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"os"
)

// LoadSPKeyFromEnv は SP の鍵と証明書（PEM）を環境変数 SAML_SP_PRIVATE_KEY・SAML_SP_CERTIFICATE から読む。
// 両方が空なら nil を返す（鍵なしでも、暗号化されていない署名つきの応答は受け取れる）。
// 学校の IdP が応答を暗号化する場合（Shibboleth の既定など）は、鍵を Secrets Manager から渡す。
func LoadSPKeyFromEnv() (crypto.Signer, *x509.Certificate, error) {
	keyPEM, certPEM := os.Getenv("SAML_SP_PRIVATE_KEY"), os.Getenv("SAML_SP_CERTIFICATE")
	if keyPEM == "" && certPEM == "" {
		return nil, nil, nil
	}
	pair, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return nil, nil, err
	}
	signer, ok := pair.PrivateKey.(crypto.Signer)
	if !ok {
		return nil, nil, errors.New("SAML_SP_PRIVATE_KEY は署名に使えない鍵です")
	}
	cert, err := x509.ParseCertificate(pair.Certificate[0])
	if err != nil {
		return nil, nil, err
	}
	return signer, cert, nil
}
