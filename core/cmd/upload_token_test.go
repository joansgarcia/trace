package cmd_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/joansgarcia/trace/core/engine"
)

func TestUploadTokenLifecycle(t *testing.T) {
	dir := newMigratedDir(t)
	createProjectWithKey(t, dir, "shop")

	created := execute(t, "upload-token", "create", "shop", "--dir="+dir)
	assertSuccess(t, created)
	first := strings.TrimSpace(created.Stdout)
	assertUploadToken(t, dir, "shop", first, nil)

	rotated := execute(t, "upload-token", "rotate", "shop", "--json", "--dir="+dir)
	assertSuccess(t, rotated)
	var second struct {
		Token string `json:"token"`
	}
	decodeJSON(t, rotated, &second)
	assertUploadToken(t, dir, "shop", first, engine.ErrUploadTokenInvalid)
	assertUploadToken(t, dir, "shop", second.Token, nil)

	assertSuccess(t, execute(t, "upload-token", "revoke", "shop", "--dir="+dir))
	assertUploadToken(t, dir, "shop", second.Token, engine.ErrUploadTokenInvalid)
}

func assertUploadToken(t *testing.T, dir, slug, token string, want error) {
	t.Helper()

	s, err := engine.Open(dir)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	defer func() { _ = s.Close() }()
	if _, err := engine.NewUploadTokens(s.Data).Authenticate(t.Context(), slug, token); !errors.Is(err, want) {
		t.Errorf("authenticate %q = %v, want %v", token, err, want)
	}
}
