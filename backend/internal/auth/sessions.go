package auth

import (
	"context"
	"fmt"

	"github.com/google/uuid"
)

// ListSessions lists active non-expired sessions for the given user.
func (s *Service) ListSessions(ctx context.Context, userID, currentSessionID uuid.UUID) ([]SessionInfo, error) {
	rows, err := s.repo.ListUserSessions(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}

	out := make([]SessionInfo, 0, len(rows))
	for _, row := range rows {
		out = append(out, SessionInfo{
			ID:         row.ID,
			UserAgent:  row.UserAgent,
			IPAddress:  row.IPAddress,
			CreatedAt:  row.CreatedAt,
			LastUsedAt: row.LastUsedAt,
			ExpiresAt:  row.ExpiresAt,
			Current:    row.ID == currentSessionID,
		})
	}
	return out, nil
}

// RevokeSession deletes a specific session owned by userID.
func (s *Service) RevokeSession(ctx context.Context, userID, targetSessionID uuid.UUID) error {
	deleted, err := s.repo.DeleteSession(ctx, targetSessionID, userID)
	if err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	if !deleted {
		return ErrSessionNotFound
	}
	return nil
}

// RevokeOtherSessions deletes all active sessions for userID except currentSessionID.
func (s *Service) RevokeOtherSessions(ctx context.Context, userID, currentSessionID uuid.UUID) (int64, error) {
	count, err := s.repo.DeleteOtherSessions(ctx, userID, currentSessionID)
	if err != nil {
		return 0, fmt.Errorf("delete other sessions: %w", err)
	}
	return count, nil
}

// CleanupExpiredSessions deletes expired sessions from storage.
func (s *Service) CleanupExpiredSessions(ctx context.Context) (int64, error) {
	return s.repo.DeleteExpiredSessions(ctx)
}
