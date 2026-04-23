package auth

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"golang.org/x/crypto/bcrypt"
)

var ErrUserNotFound = errors.New("user not found")

// LocalUser represents a local account user
type LocalUser struct {
	Subject           string // e.g., "local|admin"
	Username          string
	Email             string
	DisplayName       string
	PasswordHash      string
	PasswordMustChange bool
}

// LocalStore handles local user credential storage
type LocalStore interface {
	GetByUsername(ctx context.Context, username string) (*LocalUser, error)
	ValidatePassword(ctx context.Context, username, password string) (bool, error)
	EnsureBootstrapAdmin(ctx context.Context) error
}

// SQLiteLocalStore implements LocalStore using SQLite
type SQLiteLocalStore struct {
	db *sql.DB
}

// NewSQLiteLocalStore creates a new SQLite-backed local user store
func NewSQLiteLocalStore(db *sql.DB) *SQLiteLocalStore {
	return &SQLiteLocalStore{db: db}
}

// GetByUsername retrieves a local user by username
func (s *SQLiteLocalStore) GetByUsername(ctx context.Context, username string) (*LocalUser, error) {
	var user LocalUser
	err := s.db.QueryRowContext(ctx, `
		SELECT subject, username, email, display_name, password_hash, password_must_change
		FROM local_users
		WHERE username = ?
	`, username).Scan(&user.Subject, &user.Username, &user.Email, &user.DisplayName, &user.PasswordHash, &user.PasswordMustChange)

	if err == sql.ErrNoRows {
		return nil, ErrUserNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("get local user: %w", err)
	}

	return &user, nil
}

// ValidatePassword checks if a password is correct for a user
func (s *SQLiteLocalStore) ValidatePassword(ctx context.Context, username, password string) (bool, error) {
	user, err := s.GetByUsername(ctx, username)
	if err != nil {
		if errors.Is(err, ErrUserNotFound) {
			return false, nil
		}
		return false, err
	}

	err = bcrypt.CompareHashAndPassword([]byte(user.PasswordHash), []byte(password))
	return err == nil, nil
}

// EnsureBootstrapAdmin creates the initial admin account if no users exist
func (s *SQLiteLocalStore) EnsureBootstrapAdmin(ctx context.Context) error {
	// Check if any users exist
	var count int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM local_users`).Scan(&count)
	if err != nil {
		return fmt.Errorf("check user count: %w", err)
	}

	if count > 0 {
		return nil // Users already exist
	}

	// Create default admin with password "admin" (should be changed on first login)
	passwordHash, err := bcrypt.GenerateFromPassword([]byte("admin"), bcrypt.DefaultCost)
	if err != nil {
		return fmt.Errorf("hash bootstrap password: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO local_users (subject, username, email, display_name, password_hash, password_must_change)
		VALUES (?, ?, ?, ?, ?, ?)
	`, "local|admin", "admin", "admin@local", "Administrator", string(passwordHash), true)
	if err != nil {
		return fmt.Errorf("create bootstrap admin: %w", err)
	}

	return nil
}
