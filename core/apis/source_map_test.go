package apis_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/joansgarcia/trace/core/engine"
)

const sourceMap = `{"version":3,"sources":["src/main.ts"],"names":[],"mappings":"AAAA"}`

type openUpload struct {
	body    *io.PipeWriter
	reading chan struct{}
	status  chan int
}

func TestSourceMapUploadStoresTheMapInTheProjectOfTheToken(t *testing.T) {
	a := NewApp(t)
	project, _ := addProjectWithKey(t, a, "shop")
	token := createUploadToken(t, a, project)

	res, body := uploadSourceMap(t, a, "shop", token, strings.NewReader(sourceMap))

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200; body: %s", res.StatusCode, body)
	}
	var got struct {
		SourceMap struct {
			File    string `json:"file"`
			DebugID string `json:"debug_id"`
		} `json:"source_map"`
	}
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatalf("decode %q: %v", body, err)
	}
	if got.SourceMap.File != "/app.js" || got.SourceMap.DebugID != "85314830-023f-4cf1-a267-535f4e37bb17" {
		t.Errorf("source map = %+v, want /app.js with its debug id", got.SourceMap)
	}
	saved, err := engine.NewSourceMaps(a.Database().Data).Find(t.Context(), project.ID, "1.0.0", "/app.js")
	if err != nil || string(saved.Content) != sourceMap {
		t.Errorf("saved map = %q, %v; want the uploaded one", saved.Content, err)
	}
}

func TestSourceMapUploadRejectsTheIngestKey(t *testing.T) {
	a := NewApp(t)
	project, ingestKey := addProjectWithKey(t, a, "shop")
	createUploadToken(t, a, project)

	res, body := uploadSourceMap(t, a, "shop", ingestKey, strings.NewReader(sourceMap))

	assertError(t, res, body, http.StatusUnauthorized, "upload_token_invalid")
}

func TestSourceMapUploadReadsFewMapsAtOnce(t *testing.T) {
	a := NewApp(t)
	a.Client.Transport = &http.Transport{ExpectContinueTimeout: timeout}
	project, _ := addProjectWithKey(t, a, "shop")
	token := createUploadToken(t, a, project)
	first, second := startUpload(t, a, token), startUpload(t, a, token)
	waitSignal(t, first.reading)
	waitSignal(t, second.reading)

	third := startUpload(t, a, token)
	select {
	case <-third.reading:
		t.Error("the server reads a third map while two uploads are open")
	case <-time.After(200 * time.Millisecond):
	}

	for _, u := range []*openUpload{first, second, third} {
		waitSignal(t, u.reading)
		if _, err := io.WriteString(u.body, sourceMap); err != nil {
			t.Fatalf("write body: %v", err)
		}
		_ = u.body.Close()
		if status := <-u.status; status != http.StatusOK {
			t.Errorf("status = %d, want 200", status)
		}
	}
}

func TestSourceMapUploadExplainsWhyAMapIsRejected(t *testing.T) {
	a := NewApp(t)
	project, _ := addProjectWithKey(t, a, "shop")
	token := createUploadToken(t, a, project)

	res, body := uploadSourceMap(t, a, "shop", token, strings.NewReader(`{"version":2}`))
	assertError(t, res, body, http.StatusBadRequest, "source_map_malformed")
	if !strings.Contains(body, "version must be 3") {
		t.Errorf("body = %s, want the reason", body)
	}

	res, body = uploadSourceMap(t, a, "shop", token, strings.NewReader(`{"debugId":"0b1c2d3e-4f50-4617-8293-a4b5c6d7e8f9",`+sourceMap[1:]))
	assertError(t, res, body, http.StatusBadRequest, "debug_id_mismatch")

	chunked := io.MultiReader(strings.NewReader(strings.Repeat(" ", 50<<20)), strings.NewReader(sourceMap))
	res, body = uploadSourceMap(t, a, "shop", token, chunked)
	assertError(t, res, body, http.StatusRequestEntityTooLarge, "payload_too_large")
}

func uploadSourceMap(t *testing.T, a *App, slug, token string, content io.Reader) (*http.Response, string) {
	t.Helper()

	return a.sendRaw(t, http.MethodPut, sourceMapPath(slug), content, map[string]string{"Authorization": "Bearer " + token})
}

func sourceMapPath(slug string) string {
	query := url.Values{"release": {"1.0.0"}, "file": {"https://shop.example.com/app.js"}, "debug_id": {"85314830-023F-4CF1-A267-535F4E37BB17"}}
	return "/api/projects/" + slug + "/source-maps?" + query.Encode()
}

func startUpload(t *testing.T, a *App, token string) *openUpload {
	t.Helper()

	content, body := io.Pipe()
	upload := &openUpload{body: body, reading: make(chan struct{}), status: make(chan int, 1)}
	t.Cleanup(func() { _ = body.CloseWithError(io.ErrUnexpectedEOF) })
	trace := &httptrace.ClientTrace{Got100Continue: func() { close(upload.reading) }}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(t.Context(), trace), http.MethodPut, a.URL+sourceMapPath("shop"), content)
	if err != nil {
		t.Fatalf("build request: %v", err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Expect", "100-continue")
	go func() {
		res, err := a.Client.Do(req)
		if err != nil {
			upload.status <- 0
			return
		}
		_ = res.Body.Close()
		upload.status <- res.StatusCode
	}()
	return upload
}

func waitSignal(t *testing.T, signal <-chan struct{}) {
	t.Helper()

	select {
	case <-signal:
	case <-time.After(timeout):
		t.Fatal("the server did not read the upload")
	}
}

func createUploadToken(t *testing.T, a *App, project engine.Project) string {
	t.Helper()

	token, err := engine.NewUploadTokens(a.Database().Data).Create(t.Context(), project.ID)
	if err != nil {
		t.Fatalf("create upload token: %v", err)
	}
	return token.Token
}
