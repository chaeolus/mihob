package db

import (
	"database/sql"
	"encoding/json"
	"time"

	"github.com/mihob/mihob/internal/model"
)

func scanCert(row interface{ Scan(...any) error }) (*model.Certificate, error) {
	var c model.Certificate
	var sansJSON, credsJSON string
	var notBefore, notAfter sql.NullTime
	var autoRenew int
	err := row.Scan(
		&c.ID, &c.Name, &c.Domain, &sansJSON, &c.Source,
		&c.ACMEProvider, &c.ACMEEmail, &credsJSON,
		&c.CertPEM, &c.KeyPEM, &c.Issuer, &notBefore, &notAfter,
		&autoRenew, &c.LastError, &c.CreatedAt, &c.UpdatedAt,
	)
	if err != nil {
		return nil, err
	}
	_ = json.Unmarshal([]byte(sansJSON), &c.SANs)
	if c.SANs == nil {
		c.SANs = []string{}
	}
	_ = json.Unmarshal([]byte(credsJSON), &c.ACMECredentials)
	if notBefore.Valid {
		t := notBefore.Time
		c.NotBefore = &t
	}
	if notAfter.Valid {
		t := notAfter.Time
		c.NotAfter = &t
	}
	c.AutoRenew = autoRenew == 1
	return &c, nil
}

const certSelectSQL = `
SELECT id, name, domain, sans, source, acme_provider, acme_email, acme_credentials,
       cert_pem, key_pem, issuer, not_before, not_after, auto_renew, last_error, created_at, updated_at
FROM certificates
`

func (s *Store) scanCertWithDecrypt(row interface{ Scan(...any) error }) (*model.Certificate, error) {
	c, err := scanCert(row)
	if err != nil {
		return nil, err
	}
	c.KeyPEM = s.decryptField(c.KeyPEM)
	if c.ACMECredentials != nil {
		for k, v := range c.ACMECredentials {
			c.ACMECredentials[k] = s.decryptField(v)
		}
	}
	return c, nil
}

func (s *Store) encodeCertSecrets(c *model.Certificate) (credsJSON string, keyPEM string, err error) {
	keyPEM, err = s.encryptField(c.KeyPEM)
	if err != nil {
		return "", "", err
	}
	if len(c.ACMECredentials) == 0 {
		return "{}", keyPEM, nil
	}
	encCreds := make(map[string]string, len(c.ACMECredentials))
	for k, v := range c.ACMECredentials {
		ev, eErr := s.encryptField(v)
		if eErr != nil {
			return "", "", eErr
		}
		encCreds[k] = ev
	}
	b, mErr := json.Marshal(encCreds)
	if mErr != nil {
		return "", "", mErr
	}
	return string(b), keyPEM, nil
}

func (s *Store) ListCertificates() ([]model.Certificate, error) {
	rows, err := s.rdb().Query(certSelectSQL + ` ORDER BY sort_order ASC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Certificate{}
	for rows.Next() {
		c, err := s.scanCertWithDecrypt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}

func (s *Store) ReorderCertificates(ids []int64) error {
	return s.reorderTable("certificates", ids)
}

func (s *Store) GetCertificate(id int64) (*model.Certificate, error) {
	return s.scanCertWithDecrypt(s.rdb().QueryRow(certSelectSQL+` WHERE id = ?`, id))
}

func (s *Store) CreateCertificate(c *model.Certificate) error {
	now := time.Now().UTC()
	sansJSON, _ := json.Marshal(c.SANs)
	credsJSON, keyPEM, err := s.encodeCertSecrets(c)
	if err != nil {
		return err
	}
	res, err := s.db.Exec(
		`INSERT INTO certificates(name, domain, sans, source, acme_provider, acme_email, acme_credentials,
		 cert_pem, key_pem, issuer, not_before, not_after, auto_renew, last_error, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.Name, c.Domain, string(sansJSON), c.Source, c.ACMEProvider, c.ACMEEmail, credsJSON,
		c.CertPEM, keyPEM, c.Issuer, c.NotBefore, c.NotAfter, boolToInt(c.AutoRenew), c.LastError, now, now,
	)
	if err != nil {
		return err
	}
	c.ID, _ = res.LastInsertId()
	c.CreatedAt = now
	c.UpdatedAt = now
	return nil
}

func (s *Store) UpdateCertificate(c *model.Certificate) error {
	sansJSON, _ := json.Marshal(c.SANs)
	credsJSON, keyPEM, err := s.encodeCertSecrets(c)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`UPDATE certificates SET name=?, domain=?, sans=?, source=?, acme_provider=?, acme_email=?, acme_credentials=?,
		 cert_pem=?, key_pem=?, issuer=?, not_before=?, not_after=?, auto_renew=?, last_error=?, updated_at=?
		 WHERE id=?`,
		c.Name, c.Domain, string(sansJSON), c.Source, c.ACMEProvider, c.ACMEEmail, credsJSON,
		c.CertPEM, keyPEM, c.Issuer, c.NotBefore, c.NotAfter, boolToInt(c.AutoRenew), c.LastError, time.Now().UTC(), c.ID,
	)
	return err
}

func (s *Store) DeleteCertificate(id int64) error {
	_, err := s.db.Exec(`DELETE FROM certificates WHERE id = ?`, id)
	return err
}

func (s *Store) ListAutoRenewCerts(before time.Time) ([]model.Certificate, error) {
	rows, err := s.rdb().Query(
		certSelectSQL+` WHERE source = 'acme' AND auto_renew = 1 AND (not_after IS NULL OR not_after <= ?)`,
		before,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Certificate{}
	for rows.Next() {
		c, err := s.scanCertWithDecrypt(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *c)
	}
	return out, rows.Err()
}
