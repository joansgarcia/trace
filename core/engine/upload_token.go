package engine

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const UploadTokenPrefix = "trcu_"

var (
	ErrUploadTokenExists   = errors.New("the project already has an upload token")
	ErrUploadTokenNotFound = errors.New("upload token not found")
	ErrUploadTokenInvalid  = errors.New("the upload token is unknown, revoked or belongs to another project")
)

type UploadToken struct {
	Token     string
	CreatedAt time.Time
}

type UploadTokens struct {
	data *DB
}

func NewUploadTokens(data *DB) *UploadTokens {
	return &UploadTokens{data: data}
}

func (u *UploadTokens) Create(ctx context.Context, projectID string) (UploadToken, error) {
	token, err := newUploadToken()
	if err != nil {
		return UploadToken{}, err
	}
	err = u.data.withTx(ctx, "create upload token", func(tx *sql.Tx) error {
		if err := requireProject(ctx, tx, projectID); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, "INSERT INTO upload_tokens (project_id, token, created_at) VALUES (?, ?, ?) ON CONFLICT (project_id) DO NOTHING",
			projectID, hashSecret(token.Token), formatTime(token.CreatedAt))
		if err != nil {
			return fmt.Errorf("insert upload token: %w", err)
		}
		return requireRow(result, ErrUploadTokenExists)
	})
	if err != nil {
		return UploadToken{}, err
	}
	return token, nil
}

func (u *UploadTokens) Rotate(ctx context.Context, projectID string) (UploadToken, error) {
	token, err := newUploadToken()
	if err != nil {
		return UploadToken{}, err
	}
	result, err := u.data.Write.ExecContext(ctx, "UPDATE upload_tokens SET token = ?, created_at = ? WHERE project_id = ?",
		hashSecret(token.Token), formatTime(token.CreatedAt), projectID)
	if err != nil {
		return UploadToken{}, fmt.Errorf("rotate upload token: %w", err)
	}
	if err := requireRow(result, ErrUploadTokenNotFound); err != nil {
		return UploadToken{}, err
	}
	return token, nil
}

func (u *UploadTokens) Revoke(ctx context.Context, projectID string) error {
	result, err := u.data.Write.ExecContext(ctx, "DELETE FROM upload_tokens WHERE project_id = ?", projectID)
	if err != nil {
		return fmt.Errorf("revoke upload token: %w", err)
	}
	return requireRow(result, ErrUploadTokenNotFound)
}

func (u *UploadTokens) Authenticate(ctx context.Context, slug, token string) (Project, error) {
	project, err := scanProject(u.data.Read.QueryRowContext(ctx, "SELECT "+projectColumns+` FROM live_projects
		WHERE slug = ? AND id = (SELECT project_id FROM upload_tokens WHERE token = ?)`, slug, hashSecret(token)))
	if errors.Is(err, sql.ErrNoRows) {
		return Project{}, ErrUploadTokenInvalid
	}
	if err != nil {
		return Project{}, fmt.Errorf("authenticate upload: %w", err)
	}
	return project, nil
}

func newUploadToken() (UploadToken, error) {
	token, err := generateSecret(UploadTokenPrefix)
	if err != nil {
		return UploadToken{}, fmt.Errorf("generate upload token: %w", err)
	}
	return UploadToken{Token: token, CreatedAt: time.Now().UTC()}, nil
}
