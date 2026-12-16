package testutil

import (
	"bytes"
	"context"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/db"
)

var _ db.AuthRepository = (*MemoryAuthRepo)(nil)

// MemoryAuthRepo is an in-memory thread-safe db.AuthRepository fake for tests.
type MemoryAuthRepo struct {
	mu       sync.Mutex
	users    map[uuid.UUID]*db.User
	sessions map[uuid.UUID]*db.Session
	PingErr  error
}

// NewMemoryAuthRepo initializes an empty MemoryAuthRepo.
func NewMemoryAuthRepo() *MemoryAuthRepo {
	return &MemoryAuthRepo{
		users:    make(map[uuid.UUID]*db.User),
		sessions: make(map[uuid.UUID]*db.Session),
	}
}

func (r *MemoryAuthRepo) Ping(_ context.Context) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.PingErr
}

func (r *MemoryAuthRepo) CountUsers(_ context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return int64(len(r.users)), nil
}

func (r *MemoryAuthRepo) CreateUserWithBootstrap(_ context.Context, username, passwordHash string, allowRegistration bool) (*db.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, u := range r.users {
		if strings.EqualFold(u.Username, username) {
			return nil, db.ErrUsernameTaken
		}
	}

	role := db.RoleUser
	if len(r.users) == 0 {
		role = db.RoleAdmin
	} else if !allowRegistration {
		return nil, db.ErrRegistrationDisabled
	}

	id, err := uuid.NewV7()
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	u := &db.User{
		ID:           id,
		Username:     username,
		PasswordHash: passwordHash,
		Role:         role,
		CreatedAt:    now,
		UpdatedAt:    now,
	}
	r.users[id] = u
	cp := *u
	return &cp, nil
}

func (r *MemoryAuthRepo) GetUserByUsername(_ context.Context, username string) (*db.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, u := range r.users {
		if strings.EqualFold(u.Username, username) {
			cp := *u
			return &cp, nil
		}
	}
	return nil, db.ErrNotFound
}

func (r *MemoryAuthRepo) GetUserByID(_ context.Context, id uuid.UUID) (*db.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	u, ok := r.users[id]
	if !ok {
		return nil, db.ErrNotFound
	}
	cp := *u
	return &cp, nil
}

func (r *MemoryAuthRepo) UpdateUserPassword(
	_ context.Context,
	userID uuid.UUID,
	newPasswordHash string,
	currentSessionID uuid.UUID,
	newTokenHash []byte,
	revokeOthers bool,
) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	u, ok := r.users[userID]
	if !ok {
		return 0, db.ErrNotFound
	}
	u.PasswordHash = newPasswordHash
	u.UpdatedAt = time.Now().UTC()

	if currentSessionID != uuid.Nil && len(newTokenHash) > 0 {
		s, ok := r.sessions[currentSessionID]
		if !ok || s.UserID != userID {
			return 0, db.ErrNotFound
		}
		s.TokenHash = append([]byte(nil), newTokenHash...)
		s.LastUsedAt = time.Now().UTC()
	}

	var revoked int64
	if revokeOthers {
		for id, s := range r.sessions {
			if s.UserID == userID && id != currentSessionID {
				delete(r.sessions, id)
				revoked++
			}
		}
	}
	return revoked, nil
}

func (r *MemoryAuthRepo) CreateSession(_ context.Context, session *db.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cp := *session
	cp.TokenHash = append([]byte(nil), session.TokenHash...)
	r.sessions[session.ID] = &cp
	return nil
}

func (r *MemoryAuthRepo) GetSessionWithUserByTokenHash(_ context.Context, tokenHash []byte) (*db.Session, *db.User, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	for _, s := range r.sessions {
		if bytes.Equal(s.TokenHash, tokenHash) && s.ExpiresAt.After(now) {
			u, ok := r.users[s.UserID]
			if !ok {
				return nil, nil, db.ErrNotFound
			}
			sc := *s
			uc := *u
			return &sc, &uc, nil
		}
	}
	return nil, nil, db.ErrNotFound
}

func (r *MemoryAuthRepo) TouchSession(_ context.Context, sessionID uuid.UUID, lastUsedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s, ok := r.sessions[sessionID]; ok {
		s.LastUsedAt = lastUsedAt
	}
	return nil
}

func (r *MemoryAuthRepo) ListUserSessions(_ context.Context, userID uuid.UUID) ([]db.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	var out []db.Session
	for _, s := range r.sessions {
		if s.UserID == userID && s.ExpiresAt.After(now) {
			out = append(out, *s)
		}
	}
	return out, nil
}

func (r *MemoryAuthRepo) DeleteSession(_ context.Context, sessionID, userID uuid.UUID) (bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.sessions[sessionID]
	if !ok || s.UserID != userID {
		return false, nil
	}
	delete(r.sessions, sessionID)
	return true, nil
}

func (r *MemoryAuthRepo) DeleteOtherSessions(_ context.Context, userID, keepSessionID uuid.UUID) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	var count int64
	for id, s := range r.sessions {
		if s.UserID == userID && id != keepSessionID {
			delete(r.sessions, id)
			count++
		}
	}
	return count, nil
}

func (r *MemoryAuthRepo) DeleteExpiredSessions(_ context.Context) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now().UTC()
	var count int64
	for id, s := range r.sessions {
		if !s.ExpiresAt.After(now) {
			delete(r.sessions, id)
			count++
		}
	}
	return count, nil
}
