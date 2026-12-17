package api

import (
	"context"
	"net/http"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"

	"github.com/yasamari/tan/backend/internal/config"
)

type ListSessionsOutput struct {
	Body struct {
		Sessions []SessionResponse `json:"sessions"`
	}
}

type RevokeSessionInput struct {
	ID string `path:"id" format:"uuid" doc:"Target session ID"`
}

type RevokeSessionOutput struct {
	SetCookie []http.Cookie `header:"Set-Cookie" doc:"Cleared session cookie when revoking the current session"`
}

type RevokeOtherSessionsOutput struct {
	Body struct {
		RevokedCount int64 `json:"revoked_count" doc:"Number of other sessions revoked"`
	}
}

func registerSessionRoutes(cfg config.Config, group *huma.Group, authSvc AuthService) {
	huma.Register(group, huma.Operation{
		OperationID: "listSessions",
		Method:      http.MethodGet,
		Path:        "/auth/sessions",
		Summary:     "List active sessions",
		Description: "Lists all non-expired sessions belonging to the authenticated user.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, _ *struct{}) (*ListSessionsOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		sessions, err := authSvc.ListSessions(ctx, authCtx.User.ID, authCtx.Session.ID)
		if err != nil {
			return nil, mapAuthError(err)
		}

		items := make([]SessionResponse, 0, len(sessions))
		for _, s := range sessions {
			items = append(items, SessionResponse{
				ID:         s.ID.String(),
				UserAgent:  s.UserAgent,
				IPAddress:  s.IPAddress,
				CreatedAt:  s.CreatedAt,
				LastUsedAt: s.LastUsedAt,
				ExpiresAt:  s.ExpiresAt,
				Current:    s.Current,
			})
		}

		out := &ListSessionsOutput{}
		out.Body.Sessions = items
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID:   "revokeSession",
		Method:        http.MethodDelete,
		Path:          "/auth/sessions/{id}",
		Summary:       "Revoke session",
		Description:   "Revokes a specific active session owned by the authenticated user.",
		Tags:          []string{"Sessions"},
		DefaultStatus: http.StatusNoContent,
	}, func(ctx context.Context, input *RevokeSessionInput) (*RevokeSessionOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		targetID, err := uuid.Parse(input.ID)
		if err != nil {
			return nil, huma.Error422UnprocessableEntity(
				"Invalid session ID",
				&huma.ErrorDetail{Location: "path.id", Message: "Must be a valid UUID"},
			)
		}

		if err := authSvc.RevokeSession(ctx, authCtx.User.ID, targetID); err != nil {
			return nil, mapAuthError(err)
		}

		out := &RevokeSessionOutput{}
		if targetID == authCtx.Session.ID {
			out.SetCookie = []http.Cookie{clearSessionCookie(cfg)}
		}
		return out, nil
	})

	huma.Register(group, huma.Operation{
		OperationID: "revokeOtherSessions",
		Method:      http.MethodDelete,
		Path:        "/auth/sessions",
		Summary:     "Revoke other sessions",
		Description: "Revokes all active sessions for the current user except the current session.",
		Tags:        []string{"Sessions"},
	}, func(ctx context.Context, _ *struct{}) (*RevokeOtherSessionsOutput, error) {
		authCtx, ok := GetAuthenticatedSession(ctx)
		if !ok {
			return nil, huma.Error401Unauthorized("Authentication required")
		}
		count, err := authSvc.RevokeOtherSessions(ctx, authCtx.User.ID, authCtx.Session.ID)
		if err != nil {
			return nil, mapAuthError(err)
		}
		out := &RevokeOtherSessionsOutput{}
		out.Body.RevokedCount = count
		return out, nil
	})
}
