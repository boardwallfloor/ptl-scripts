package store

import (
	"database/sql"
	"errors"
	"time"
)

// AdminUser is a back-office user.
type AdminUser struct {
	ID           int64
	Email        string
	PasswordHash string
	CreatedAt    string
}

// Session is an authenticated admin session (token stored hashed).
type Session struct {
	TokenHash string
	AdminID   int64
	CSRFToken string
	ExpiresAt string
	Email     string
}

// CountAdmins returns the number of admin users.
func (s *Store) CountAdmins() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM admin_users`).Scan(&n)
	return n, err
}

// AdminByEmail loads an admin user by email.
func (s *Store) AdminByEmail(email string) (AdminUser, error) {
	var u AdminUser
	err := s.db.QueryRow(`SELECT id, email, password_hash, created_at FROM admin_users WHERE email = ? COLLATE NOCASE`, email).
		Scan(&u.ID, &u.Email, &u.PasswordHash, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return u, ErrNotFound
	}
	return u, err
}

// CreateAdmin inserts an admin user.
func (s *Store) CreateAdmin(email, passwordHash string) (int64, error) {
	res, err := s.db.Exec(`INSERT INTO admin_users(email, password_hash) VALUES (?, ?)`, email, passwordHash)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// UpdateAdminPassword sets a new password hash for an email.
func (s *Store) UpdateAdminPassword(email, passwordHash string) error {
	res, err := s.db.Exec(`UPDATE admin_users SET password_hash = ? WHERE email = ? COLLATE NOCASE`, passwordHash, email)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateSession stores a hashed session token with an expiry time.
func (s *Store) CreateSession(tokenHash string, adminID int64, csrfToken string, ttl time.Duration) error {
	expires := time.Now().UTC().Add(ttl).Format("2006-01-02 15:04:05")
	_, err := s.db.Exec(`INSERT INTO sessions(token_hash, admin_id, csrf_token, expires_at) VALUES (?, ?, ?, ?)`, tokenHash, adminID, csrfToken, expires)
	return err
}

// SessionByTokenHash returns a non-expired session joined with the admin email.
func (s *Store) SessionByTokenHash(tokenHash string) (Session, error) {
	var sess Session
	err := s.db.QueryRow(`SELECT s.token_hash, s.admin_id, s.csrf_token, s.expires_at, a.email
		FROM sessions s JOIN admin_users a ON a.id = s.admin_id
		WHERE s.token_hash = ? AND s.expires_at > ?`, tokenHash, nowUTC()).
		Scan(&sess.TokenHash, &sess.AdminID, &sess.CSRFToken, &sess.ExpiresAt, &sess.Email)
	if errors.Is(err, sql.ErrNoRows) {
		return sess, ErrNotFound
	}
	return sess, err
}

// DeleteSession removes one session.
func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

// DeleteExpiredSessions cleans up expired sessions.
func (s *Store) DeleteExpiredSessions() error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE expires_at <= ?`, nowUTC())
	return err
}
