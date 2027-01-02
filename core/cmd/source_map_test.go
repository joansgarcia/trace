package cmd_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joansgarcia/trace/core/engine"
)

const (
	sourceMap     = `{"version":3,"sources":["src/main.ts"],"names":[],"mappings":"AAAA"}`
	bundleDebugID = "85314830-023f-4cf1-a267-535f4e37bb17"
)

func TestSourceMapUploadStoresAndListsTheMapsOfADirectory(t *testing.T) {
	server, token := startServerWithUploadToken(t, "shop")
	build := writeBuild(t, map[string]string{
		"index.html":            "<script src=/static/assets/index.js></script>",
		"assets/index.js":       "run()\n//# debugId=" + bundleDebugID + "\n//# sourceMappingURL=index.js.map\n",
		"assets/index.js.map":   sourceMap,
		"assets/50%.js.map":     sourceMap,
		"assets/styles.css.map": sourceMap,
	})
	t.Setenv("TRACE_UPLOAD_TOKEN", token)

	res := execute(t, "source-map", "upload", "shop", build, "--url=http://"+server.Addr(), "--release=1.0.0",
		"--url-prefix=https://cdn.example.com/static/", "--json")

	assertSuccess(t, res)
	var got struct {
		SourceMaps []struct {
			File    string `json:"file"`
			DebugID string `json:"debug_id"`
		} `json:"source_maps"`
	}
	decodeJSON(t, res, &got)
	if len(got.SourceMaps) != 2 || got.SourceMaps[0].File != "/static/assets/50%.js" ||
		got.SourceMaps[1].File != "/static/assets/index.js" || got.SourceMaps[1].DebugID != bundleDebugID {
		t.Errorf("source maps = %+v, want both scripts under /static/assets, index.js with its debug id", got.SourceMaps)
	}
	projects, err := server.Projects().List(t.Context())
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if _, err := engine.NewSourceMaps(server.Database().Data).FindByDebugID(t.Context(), projects[0].ID, bundleDebugID); err != nil {
		t.Errorf("find the uploaded map: %v", err)
	}
}

func TestSourceMapUploadFailsNamingTheRejectedFile(t *testing.T) {
	server, token := startServerWithUploadToken(t, "shop")
	build := writeBuild(t, map[string]string{"a.js.map": sourceMap, "b.js.map": `{"version":2}`})

	res := execute(t, "source-map", "upload", "shop", build, "--url=http://"+server.Addr(), "--release=1.0.0", "--upload-token="+token)

	assertFailure(t, res, "b.js.map: malformed source map: version must be 3")
	if !strings.Contains(res.Stdout, "/a.js") {
		t.Errorf("stdout = %q, want the map stored before the failure", res.Stdout)
	}
}

func TestSourceMapUploadNeedsAReleaseOnlyWithoutDebugID(t *testing.T) {
	server, token := startServerWithUploadToken(t, "shop")
	build := writeBuild(t, map[string]string{
		"a.js":     "run()\n//# debugId=" + bundleDebugID + "\n",
		"a.js.map": sourceMap,
		"b.js.map": sourceMap,
	})

	res := execute(t, "source-map", "upload", "shop", build, "--url=http://"+server.Addr(), "--upload-token="+token)

	assertFailure(t, res, "b.js.map: some fields are invalid; release: required")
	if !strings.Contains(res.Stdout, bundleDebugID) {
		t.Errorf("stdout = %q, want the map with a debug id stored", res.Stdout)
	}
}

func TestSourceMapUploadAcceptsAURLPrefixWithoutHost(t *testing.T) {
	server, token := startServerWithUploadToken(t, "shop")
	build := writeBuild(t, map[string]string{"index.js.map": sourceMap})

	res := execute(t, "source-map", "upload", "shop", build, "--url=http://"+server.Addr(), "--release=1.0.0",
		"--url-prefix=app:///", "--upload-token="+token)

	assertSuccess(t, res)
	if !strings.Contains(res.Stdout, "\n/index.js ") {
		t.Errorf("stdout = %q, want the script stored as /index.js", res.Stdout)
	}
}

func TestSourceMapUploadFailsWithoutSourceMaps(t *testing.T) {
	build := writeBuild(t, map[string]string{"index.js": "run()"})

	res := execute(t, "source-map", "upload", "shop", build, "--url=http://127.0.0.1:1", "--release=1.0.0", "--upload-token=trcu_x")

	assertFailure(t, res, "no source maps")
}

func startServerWithUploadToken(t *testing.T, slug string) (*runningServer, string) {
	t.Helper()

	dir := newMigratedDir(t)
	createProjectWithKey(t, dir, slug)
	created := execute(t, "upload-token", "create", slug, "--dir="+dir)
	assertSuccess(t, created)
	return startServer(t, dir), strings.TrimSpace(created.Stdout)
}

func writeBuild(t *testing.T, files map[string]string) string {
	t.Helper()

	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatalf("create build directory: %v", err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatalf("write build file: %v", err)
		}
	}
	return dir
}
