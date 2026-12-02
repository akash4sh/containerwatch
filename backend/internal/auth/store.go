// Package auth manages locally authenticated users and database-backed sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Role string

const (
	Admin    Role = "admin"
	Operator Role = "operator"
	Viewer   Role = "viewer"
)

type User struct {
	ID          string `json:"id"`
	Email       string `json:"email"`
	DisplayName string `json:"display_name"`
	Role        Role   `json:"role"`
}

type Store struct {
	pool      *pgxpool.Pool
	ttl       time.Duration
	dummyHash string
}

var (
	ErrUnauthenticated = errors.New("invalid credentials or session")
	ErrBootstrapClosed = errors.New("bootstrap is only available before the first user is created")
)

func New(pool *pgxpool.Pool, ttl time.Duration) *Store {
	return &Store{pool: pool, ttl: ttl, dummyHash: HashPassword(rand.Text())}
}

func Bootstrap(ctx context.Context, pool *pgxpool.Pool, email, password string) error {
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if !utf8.ValidString(password) || utf8.RuneCountInString(password) < MinPassword || len(password) > MaxPassword {
		return errors.New("bootstrap password must have at least 15 characters and at most 1024 bytes")
	}
	hash := HashPassword(password)
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		// Serialize bootstrap against concurrent attempts and future user writes.
		if _, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
			return err
		}
		state, err := tx.Exec(ctx, `UPDATE installation SET bootstrapped_at = now()
			WHERE bootstrapped_at IS NULL AND NOT EXISTS (SELECT 1 FROM users)`)
		if err != nil {
			return err
		}
		if state.RowsAffected() != 1 {
			return ErrBootstrapClosed
		}
		_, err = tx.Exec(ctx, "INSERT INTO users (email, password_hash, display_name, role) VALUES ($1, $2, $3, $4)",
			email, hash, "Administrator", Admin)
		return err
	})
}

func (s *Store) Login(ctx context.Context, email, password, previousToken string) (User, string, time.Time, error) {
	var user User
	var hash string
	var active bool
	err := s.pool.QueryRow(ctx, `SELECT id, email, display_name, role, password_hash, is_active
		FROM users WHERE email = $1`, email).Scan(&user.ID, &user.Email, &user.DisplayName, &user.Role, &hash, &active)
	if errors.Is(err, pgx.ErrNoRows) {
		hash = s.dummyHash
	} else if err != nil {
		return User{}, "", time.Time{}, err
	}
	if !verifyPassword(password, hash) || !active {
		return User{}, "", time.Time{}, ErrUnauthenticated
	}

	var random [32]byte
	rand.Read(random[:])
	token := base64.RawURLEncoding.EncodeToString(random[:])
	sum := sha256.Sum256(random[:])
	var expiry time.Time
	err = pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		// Recheck active status and the verified hash when creating the session.
		err := tx.QueryRow(ctx, `UPDATE users SET last_login_at = now()
			WHERE id = $1 AND is_active AND password_hash = $2
			RETURNING display_name, role`, user.ID, hash).Scan(&user.DisplayName, &user.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrUnauthenticated
		}
		if err != nil {
			return err
		}
		if oldHash := tokenHash(previousToken); oldHash != nil {
			if _, err := tx.Exec(ctx, revokeSessionSQL, oldHash); err != nil {
				return err
			}
		}
		return tx.QueryRow(ctx, `INSERT INTO sessions (user_id, token_hash, expires_at)
			VALUES ($1, $2, now() + ($3 * interval '1 second')) RETURNING expires_at`,
			user.ID, sum[:], s.ttl.Seconds()).Scan(&expiry)
	})
	if err != nil {
		return User{}, "", time.Time{}, err
	}
	return user, token, expiry.UTC(), nil
}

func (s *Store) SessionUser(ctx context.Context, token string) (User, error) {
	hash := tokenHash(token)
	if hash == nil {
		return User{}, ErrUnauthenticated
	}
	var user User
	err := s.pool.QueryRow(ctx, `SELECT users.id, users.email, users.display_name, users.role
		FROM sessions JOIN users ON users.id = sessions.user_id
		WHERE token_hash = $1 AND revoked_at IS NULL AND expires_at > now() AND is_active`, hash).
		Scan(&user.ID, &user.Email, &user.DisplayName, &user.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrUnauthenticated
	}
	return user, err
}

const revokeSessionSQL = "UPDATE sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL"

func (s *Store) Revoke(ctx context.Context, token string) error {
	hash := tokenHash(token)
	if hash == nil {
		return ErrUnauthenticated
	}
	_, err := s.pool.Exec(ctx, revokeSessionSQL, hash)
	return err
}

func (s *Store) DeleteExpired(ctx context.Context) error {
	_, err := s.pool.Exec(ctx, "DELETE FROM sessions WHERE expires_at <= now()")
	return err
}

func tokenHash(token string) []byte {
	if len(token) != 43 {
		return nil
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(decoded) != 32 {
		return nil
	}
	sum := sha256.Sum256(decoded)
	return sum[:]
}
