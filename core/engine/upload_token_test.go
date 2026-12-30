package engine_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/joansgarcia/trace/core/engine"
)

func TestUploadTokenAuthenticatesItsProject(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	tokens := engine.NewUploadTokens(e.Data)
	token := createUploadToken(t, tokens, project)

	got, err := tokens.Authenticate(t.Context(), project.Slug, token)

	if err != nil || got.ID != project.ID {
		t.Errorf("authenticate = %q, %v; want project %q", got.ID, err, project.ID)
	}
	if !strings.HasPrefix(token, "trcu_") {
		t.Errorf("token = %q, want the prefix trcu_", token)
	}
}

func TestUploadAuthenticationRejectsOtherCredentials(t *testing.T) {
	cases := []struct {
		name       string
		credential func(t *testing.T, e *endpoint, tokens *engine.UploadTokens, project engine.Project, ingestKey, token string) string
	}{
		{
			name: "missing token",
			credential: func(*testing.T, *endpoint, *engine.UploadTokens, engine.Project, string, string) string {
				return ""
			},
		},
		{
			name: "ingest key",
			credential: func(_ *testing.T, _ *endpoint, _ *engine.UploadTokens, _ engine.Project, ingestKey, _ string) string {
				return ingestKey
			},
		},
		{
			name: "token of another project",
			credential: func(t *testing.T, e *endpoint, tokens *engine.UploadTokens, _ engine.Project, _, _ string) string {
				other, _ := createProject(t, e)
				return createUploadToken(t, tokens, other)
			},
		},
		{
			name: "revoked token",
			credential: func(t *testing.T, _ *endpoint, tokens *engine.UploadTokens, project engine.Project, _, token string) string {
				if err := tokens.Revoke(t.Context(), project.ID); err != nil {
					t.Fatalf("revoke token: %v", err)
				}
				return token
			},
		},
		{
			name: "token replaced by a rotation",
			credential: func(t *testing.T, _ *endpoint, tokens *engine.UploadTokens, project engine.Project, _, token string) string {
				if _, err := tokens.Rotate(t.Context(), project.ID); err != nil {
					t.Fatalf("rotate token: %v", err)
				}
				return token
			},
		},
		{
			name: "token of a deleted project",
			credential: func(t *testing.T, e *endpoint, _ *engine.UploadTokens, project engine.Project, _, token string) string {
				if err := e.Projects.Delete(t.Context(), project.ID, time.Now()); err != nil {
					t.Fatalf("delete project: %v", err)
				}
				return token
			},
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEndpoint(t)
			project, ingestKey := createProject(t, e)
			tokens := engine.NewUploadTokens(e.Data)
			token := createUploadToken(t, tokens, project)
			credential := c.credential(t, e, tokens, project, ingestKey, token)

			_, err := tokens.Authenticate(t.Context(), project.Slug, credential)

			if !errors.Is(err, engine.ErrUploadTokenInvalid) {
				t.Errorf("error = %v, want %v", err, engine.ErrUploadTokenInvalid)
			}
		})
	}
}

func TestRotatedUploadTokenAuthenticatesItsProject(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	tokens := engine.NewUploadTokens(e.Data)
	createUploadToken(t, tokens, project)

	rotated, err := tokens.Rotate(t.Context(), project.ID)
	if err != nil {
		t.Fatalf("rotate token: %v", err)
	}

	got, err := tokens.Authenticate(t.Context(), project.Slug, rotated.Token)
	if err != nil || got.ID != project.ID {
		t.Errorf("authenticate = %q, %v; want project %q", got.ID, err, project.ID)
	}
}

func TestSecondUploadTokenIsRefusedAndKeepsTheFirst(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	tokens := engine.NewUploadTokens(e.Data)
	token := createUploadToken(t, tokens, project)

	_, err := tokens.Create(t.Context(), project.ID)

	if !errors.Is(err, engine.ErrUploadTokenExists) {
		t.Errorf("error = %v, want %v", err, engine.ErrUploadTokenExists)
	}
	if _, err := tokens.Authenticate(t.Context(), project.Slug, token); err != nil {
		t.Errorf("authenticate with the first token: %v", err)
	}
}

func TestMissingUploadTokenCannotBeRotatedOrRevoked(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	tokens := engine.NewUploadTokens(e.Data)

	_, rotateErr := tokens.Rotate(t.Context(), project.ID)
	revokeErr := tokens.Revoke(t.Context(), project.ID)

	if !errors.Is(rotateErr, engine.ErrUploadTokenNotFound) || !errors.Is(revokeErr, engine.ErrUploadTokenNotFound) {
		t.Errorf("rotate = %v, revoke = %v; want %v", rotateErr, revokeErr, engine.ErrUploadTokenNotFound)
	}
}

func createUploadToken(t *testing.T, tokens *engine.UploadTokens, project engine.Project) string {
	t.Helper()

	token, err := tokens.Create(t.Context(), project.ID)
	if err != nil {
		t.Fatalf("create upload token: %v", err)
	}
	return token.Token
}
