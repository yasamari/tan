package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/uptrace/bun"
	"github.com/uptrace/bun/driver/pgdriver"
)

var (
	ErrNotFound             = errors.New("record not found")
	ErrUsernameTaken        = errors.New("username already taken")
	ErrRegistrationDisabled = errors.New("registration is disabled")
)

const bootstrapLockID int64 = 74616e01

// AuthRepository abstracts persistence operations for users and sessions.
type AuthRepository interface {
	Ping(ctx context.Context) error
	CountUsers(ctx context.Context) (int64, error)
	CreateUserWithBootstrap(ctx context.Context, username, passwordHash string, allowRegistration bool) (*User, error)
	GetUserByUsername(ctx context.Context, username string) (*User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (*User, error)
	UpdateUserPassword(ctx context.Context, userID uuid.UUID, newPasswordHash string, currentSessionID uuid.UUID, newTokenHash []byte, revokeOthers bool) (int64, error)
	CreateSession(ctx context.Context, session *Session) error
	GetSessionWithUserByTokenHash(ctx context.Context, tokenHash []byte) (*Session, *User, error)
	TouchSession(ctx context.Context, sessionID uuid.UUID, lastUsedAt time.Time) error
	ListUserSessions(ctx context.Context, userID uuid.UUID) ([]Session, error)
	DeleteSession(ctx context.Context, sessionID, userID uuid.UUID) (bool, error)
	DeleteOtherSessions(ctx context.Context, userID, keepSessionID uuid.UUID) (int64, error)
	DeleteExpiredSessions(ctx context.Context) (int64, error)
}

// BunAuthRepository implements AuthRepository using Bun and PostgreSQL.
type BunAuthRepository struct {
	db *bun.DB
}

// NewAuthRepository returns a Bun-backed AuthRepository.
func NewAuthRepository(db *bun.DB) *BunAuthRepository {
	return &BunAuthRepository{db: db}
}

func (r *BunAuthRepository) Ping(ctx context.Context) error {
	return r.db.PingContext(ctx)
}

func (r *BunAuthRepository) CountUsers(ctx context.Context) (int64, error) {
	return r.db.NewSelect().Model((*User)(nil)).Count(ctx)
}

func (r *BunAuthRepository) CreateUserWithBootstrap(
	ctx context.Context,
	username, passwordHash string,
	allowRegistration bool,
) (*User, error) {
	var created *User
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		// Serialize first-user admin bootstrap across concurrent requests.
		if _, err := tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(?)", bootstrapLockID); err != nil {
			return fmt.Errorf("acquire bootstrap lock: %w", err)
		}

		count, err := tx.NewSelect().Model((*User)(nil)).Count(ctx)
		if err != nil {
			return err
		}

		role := RoleUser
		if count == 0 {
			role = RoleAdmin
		} else if !allowRegistration {
			return ErrRegistrationDisabled
		}

		id, err := uuid.NewV7()
		if err != nil {
			return fmt.Errorf("generate user id: %w", err)
		}

		now := time.Now().UTC()
		user := &User{
			ID:           id,
			Username:     username,
			PasswordHash: passwordHash,
			Role:         role,
			CreatedAt:    now,
			UpdatedAt:    now,
		}

		if _, err := tx.NewInsert().Model(user).Exec(ctx); err != nil {
			if isUniqueViolation(err) {
				return ErrUsernameTaken
			}
			return err
		}

		created = user
		return nil
	})
	if err != nil {
		return nil, err
	}
	return created, nil
}

func (r *BunAuthRepository) GetUserByUsername(ctx context.Context, username string) (*User, error) {
	user := new(User)
	err := r.db.NewSelect().
		Model(user).
		Where("LOWER(username) = LOWER(?)", username).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return user, nil
}

func (r *BunAuthRepository) GetUserByID(ctx context.Context, id uuid.UUID) (*User, error) {
	user := new(User)
	err := r.db.NewSelect().
		Model(user).
		Where("id = ?", id).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	return user, nil
}

func (r *BunAuthRepository) UpdateUserPassword(
	ctx context.Context,
	userID uuid.UUID,
	newPasswordHash string,
	currentSessionID uuid.UUID,
	newTokenHash []byte,
	revokeOthers bool,
) (int64, error) {
	var revokedCount int64
	err := r.db.RunInTx(ctx, nil, func(ctx context.Context, tx bun.Tx) error {
		now := time.Now().UTC()
		res, err := tx.NewUpdate().
			Model((*User)(nil)).
			Set("password_hash = ?", newPasswordHash).
			Set("updated_at = ?", now).
			Where("id = ?", userID).
			Exec(ctx)
		if err != nil {
			return err
		}
		affected, err := res.RowsAffected()
		if err != nil {
			return err
		}
		if affected == 0 {
			return ErrNotFound
		}

		if currentSessionID != uuid.Nil && len(newTokenHash) > 0 {
			res, err := tx.NewUpdate().
				Model((*Session)(nil)).
				Set("token_hash = ?", newTokenHash).
				Set("last_used_at = ?", now).
				Where("id = ? AND user_id = ?", currentSessionID, userID).
				Exec(ctx)
			if err != nil {
				return err
			}
			sessAffected, err := res.RowsAffected()
			if err != nil {
				return err
			}
			if sessAffected == 0 {
				return ErrNotFound
			}
		}

		if revokeOthers {
			delRes, err := tx.NewDelete().
				Model((*Session)(nil)).
				Where("user_id = ? AND id != ?", userID, currentSessionID).
				Exec(ctx)
			if err != nil {
				return err
			}
			revokedCount, err = delRes.RowsAffected()
			if err != nil {
				return err
			}
		}

		return nil
	})
	if err != nil {
		return 0, err
	}
	return revokedCount, nil
}

func (r *BunAuthRepository) CreateSession(ctx context.Context, session *Session) error {
	_, err := r.db.NewInsert().Model(session).Exec(ctx)
	return err
}

func (r *BunAuthRepository) GetSessionWithUserByTokenHash(ctx context.Context, tokenHash []byte) (*Session, *User, error) {
	sess := new(Session)
	err := r.db.NewSelect().
		Model(sess).
		Relation("User").
		Where("s.token_hash = ?", tokenHash).
		Where("s.expires_at > ?", time.Now().UTC()).
		Limit(1).
		Scan(ctx)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil, ErrNotFound
		}
		return nil, nil, err
	}
	if sess.User == nil {
		return nil, nil, ErrNotFound
	}
	return sess, sess.User, nil
}

func (r *BunAuthRepository) TouchSession(ctx context.Context, sessionID uuid.UUID, lastUsedAt time.Time) error {
	_, err := r.db.NewUpdate().
		Model((*Session)(nil)).
		Set("last_used_at = ?", lastUsedAt).
		Where("id = ?", sessionID).
		Exec(ctx)
	return err
}

func (r *BunAuthRepository) ListUserSessions(ctx context.Context, userID uuid.UUID) ([]Session, error) {
	var sessions []Session
	err := r.db.NewSelect().
		Model(&sessions).
		Where("user_id = ?", userID).
		Where("expires_at > ?", time.Now().UTC()).
		Order("last_used_at DESC").
		Scan(ctx)
	if err != nil {
		return nil, err
	}
	return sessions, nil
}

func (r *BunAuthRepository) DeleteSession(ctx context.Context, sessionID, userID uuid.UUID) (bool, error) {
	res, err := r.db.NewDelete().
		Model((*Session)(nil)).
		Where("id = ? AND user_id = ?", sessionID, userID).
		Exec(ctx)
	if err != nil {
		return false, err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

func (r *BunAuthRepository) DeleteOtherSessions(ctx context.Context, userID, keepSessionID uuid.UUID) (int64, error) {
	res, err := r.db.NewDelete().
		Model((*Session)(nil)).
		Where("user_id = ? AND id != ?", userID, keepSessionID).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (r *BunAuthRepository) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	res, err := r.db.NewDelete().
		Model((*Session)(nil)).
		Where("expires_at <= ?", time.Now().UTC()).
		Exec(ctx)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func isUniqueViolation(err error) bool {
	var pgErr pgdriver.Error
	return errors.As(err, &pgErr) && pgErr.Field('C') == "23505"
}
