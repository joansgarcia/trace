package apis

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/joansgarcia/trace/core/engine"
)

const (
	maxConcurrentUploads = 2
	uploadReadTimeout    = 5 * time.Minute
)

type sourceMapItem struct {
	Release string `json:"release"`
	File    string `json:"file"`
	DebugID string `json:"debug_id"`
}

func (a *API) authenticateUpload(next func(http.ResponseWriter, *http.Request, engine.Project)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		project, err := a.UploadTokens.Authenticate(r.Context(), r.PathValue("slug"), token)
		if err != nil {
			a.fail(w, err)
			return
		}
		next(w, r, project)
	})
}

func (a *API) uploadSourceMap(w http.ResponseWriter, r *http.Request, project engine.Project) {
	if r.ContentLength > engine.MaxSourceMapSize {
		a.fail(w, engine.ErrSourceMapTooLarge)
		return
	}
	select {
	case a.uploadSlots <- struct{}{}:
		defer func() { <-a.uploadSlots }()
	case <-r.Context().Done():
		return
	}
	content, err := readSourceMap(w, r)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		a.fail(w, engine.ErrSourceMapTooLarge)
		return
	case err != nil:
		writeError(w, http.StatusBadRequest, apiError{Code: codeInvalidRequest, Message: "the body could not be read"})
		return
	}

	query := r.URL.Query()
	saved, err := a.SourceMaps.Save(r.Context(), project.ID, engine.SourceMap{
		Release: query.Get("release"),
		File:    query.Get("file"),
		DebugID: query.Get("debug_id"),
		Content: content,
	})
	a.respondJSON(w, err, http.StatusOK, map[string]sourceMapItem{
		"source_map": {Release: saved.Release, File: saved.File, DebugID: saved.DebugID},
	})
}

func readSourceMap(w http.ResponseWriter, r *http.Request) ([]byte, error) {
	connection := http.NewResponseController(w)
	if err := connection.SetReadDeadline(time.Now().Add(uploadReadTimeout)); err != nil {
		return nil, err
	}
	content, err := io.ReadAll(http.MaxBytesReader(w, r.Body, engine.MaxSourceMapSize))
	if err != nil {
		return nil, err
	}
	// net/http cancels the request if the deadline passes after the body is read.
	return content, connection.SetReadDeadline(time.Time{})
}
