package engine_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/joansgarcia/trace/core/engine"
)

const (
	firstMap     = `{"version":3,"sources":["src/main.ts"],"names":[],"mappings":"AAAA"}`
	secondMap    = `{"version":3,"sources":["src/other.ts"],"names":[],"mappings":"AACA"}`
	debugID      = "85314830-023f-4cf1-a267-535f4e37bb17"
	otherDebugID = "0b1c2d3e-4f50-4617-8293-a4b5c6d7e8f9"
)

func TestSourceMapIsFoundByReleaseAndFileAndByDebugID(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	saveSourceMap(t, maps, project, engine.SourceMap{
		Release: "1.0.0", File: "https://shop.example.com/assets/%5Bid%5D.js?v=2", DebugID: strings.ToUpper(debugID), Content: []byte(firstMap),
	})

	byFile, fileErr := maps.Find(t.Context(), project.ID, "1.0.0", "https://cdn.example.com/assets/[id].js")
	byDebugID, debugErr := maps.FindByDebugID(t.Context(), project.ID, debugID)

	if fileErr != nil || string(byFile.Content) != firstMap {
		t.Errorf("find by file = %q, %v; want the uploaded map", byFile.Content, fileErr)
	}
	if debugErr != nil || string(byDebugID.Content) != firstMap {
		t.Errorf("find by debug id = %q, %v; want the uploaded map", byDebugID.Content, debugErr)
	}
}

func TestUploadingTheSameFileAndReleaseWithoutDebugIDReplacesTheSourceMap(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(firstMap)})
	saveSourceMap(t, maps, project, engine.SourceMap{Release: "2.0.0", File: "/app.js", Content: []byte(firstMap)})

	saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(secondMap)})

	assertSourceMap(t, maps, project, "1.0.0", secondMap)
	assertSourceMap(t, maps, project, "2.0.0", firstMap)
}

func TestUploadingTheSameDebugIDKeepsOnlyTheLastReleaseAndFile(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/old.js", DebugID: debugID, Content: []byte(firstMap)})

	saveSourceMap(t, maps, project, engine.SourceMap{Release: "2.0.0", File: "/app.js", DebugID: strings.ToUpper(debugID), Content: []byte(secondMap)})

	assertSourceMap(t, maps, project, "2.0.0", secondMap)
	if got, err := maps.FindByDebugID(t.Context(), project.ID, debugID); err != nil || string(got.Content) != secondMap {
		t.Errorf("find by debug id = %q, %v; want the last upload", got.Content, err)
	}
	if _, err := maps.Find(t.Context(), project.ID, "1.0.0", "/old.js"); !errors.Is(err, engine.ErrSourceMapNotFound) {
		t.Errorf("find by the previous release and file = %v, want %v", err, engine.ErrSourceMapNotFound)
	}
}

func TestSourceMapsOfOneFileWithDifferentDebugIDsAreAllKept(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: debugID, Content: []byte(firstMap)})

	saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: otherDebugID, Content: []byte(secondMap)})

	if got, err := maps.FindByDebugID(t.Context(), project.ID, debugID); err != nil || string(got.Content) != firstMap {
		t.Errorf("find by the first debug id = %q, %v; want its own map", got.Content, err)
	}
	assertSourceMap(t, maps, project, "1.0.0", secondMap)
}

func TestSourceMapWithDebugIDNeedsNoRelease(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)

	saveSourceMap(t, maps, project, engine.SourceMap{File: "/app.js", DebugID: debugID, Content: []byte(firstMap)})

	if got, err := maps.FindByDebugID(t.Context(), project.ID, debugID); err != nil || string(got.Content) != firstMap {
		t.Errorf("find by debug id = %q, %v; want the uploaded map", got.Content, err)
	}
	if _, err := maps.Find(t.Context(), project.ID, "", "/app.js"); !errors.Is(err, engine.ErrSourceMapNotFound) {
		t.Errorf("find by file without a release = %v, want %v", err, engine.ErrSourceMapNotFound)
	}
}

func TestSourceMapsStayInTheirProject(t *testing.T) {
	e := newEndpoint(t)
	owner, _ := createProject(t, e)
	other, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	saveSourceMap(t, maps, owner, engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: debugID, Content: []byte(firstMap)})

	_, fileErr := maps.Find(t.Context(), other.ID, "1.0.0", "/app.js")
	_, debugErr := maps.FindByDebugID(t.Context(), other.ID, debugID)
	if !errors.Is(fileErr, engine.ErrSourceMapNotFound) || !errors.Is(debugErr, engine.ErrSourceMapNotFound) {
		t.Errorf("find from another project = %v by file, %v by debug id; want %v", fileErr, debugErr, engine.ErrSourceMapNotFound)
	}

	saveSourceMap(t, maps, other, engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: debugID, Content: []byte(secondMap)})
	assertSourceMap(t, maps, owner, "1.0.0", firstMap)
	if got, err := maps.FindByDebugID(t.Context(), owner.ID, debugID); err != nil || string(got.Content) != firstMap {
		t.Errorf("find by debug id = %q, %v; want the map of its own project", got.Content, err)
	}
}

func TestInvalidSourceMapIsRejectedWithItsReasonAndNotSaved(t *testing.T) {
	cases := []struct {
		name string
		m    engine.SourceMap
		want string
	}{
		{"truncated JSON", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(firstMap[:40])}, "not valid JSON"},
		{"another JSON document", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"name":"shop"}`)}, "version must be 3"},
		{"no mappings", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sources":["a.ts"]}`)}, "mappings"},
		{"mappings outside the VLQ alphabet", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sources":["a.ts"],"mappings":"!!!"}`)}, "mappings"},
		{"mappings cut in the middle of a number", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sources":["a.ts"],"mappings":"AAAg"}`)}, "mappings"},
		{"mapping with two fields", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sources":["a.ts"],"mappings":"AA"}`)}, "mappings"},
		{"mapping to a missing source", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sources":["a.ts"],"mappings":"AAAA,CCAA"}`)}, "missing source"},
		{"mapping to a missing name", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sources":["a.ts"],"names":[],"mappings":"AAAAA"}`)}, "missing name"},
		{"section that is not an object", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sections":[1]}`)}, "sections"},
		{"section without a map", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sections":[{"offset":{"line":0,"column":0}}]}`)}, "sections[0]"},
		{"section with a broken map", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(`{"version":3,"sections":[{"offset":{"line":0,"column":0},"map":{"version":3,"sources":[],"mappings":"!"}}]}`)}, "sections[0]"},
		{"too large", engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: make([]byte, 50<<20+1)}, "50 MiB"},
		{"no release and no debug id", engine.SourceMap{File: "/app.js", Content: []byte(firstMap)}, "release: required"},
		{"no file", engine.SourceMap{Release: "1.0.0", File: "https://shop.example.com/", Content: []byte(firstMap)}, "file: required"},
		{"debug id that is not a UUID", engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: "main", Content: []byte(firstMap)}, "debug_id: invalid"},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEndpoint(t)
			project, _ := createProject(t, e)
			maps := engine.NewSourceMaps(e.Data)

			_, err := maps.Save(t.Context(), project.ID, c.m)

			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("error = %v, want one containing %q", err, c.want)
			}
			if _, err := maps.Find(t.Context(), project.ID, c.m.Release, c.m.File); !errors.Is(err, engine.ErrSourceMapNotFound) {
				t.Errorf("find after the rejection = %v, want %v", err, engine.ErrSourceMapNotFound)
			}
		})
	}
}

func TestValidSourceMapShapesAreAccepted(t *testing.T) {
	cases := []struct{ name, content string }{
		{"lines, negative deltas and names", `{"version":3,"sources":["a.ts",null],"names":["run"],"mappings":"AAAAA,CCCC;;ADDD,gBAAgB"}`},
		{"script without mappings", `{"version":3,"sources":[],"names":[],"mappings":""}`},
		{"sections", `{"version":3,"sections":[{"offset":{"line":2,"column":0},"map":` + firstMap + `}]}`},
		{"script without sections", `{"version":3,"sources":[],"sections":[]}`},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := newEndpoint(t)
			project, _ := createProject(t, e)

			saveSourceMap(t, engine.NewSourceMaps(e.Data), project, engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(c.content)})
		})
	}
}

func TestSourceMapTakesTheDebugIDWrittenInIt(t *testing.T) {
	for _, field := range []string{"debugId", "debug_id"} {
		t.Run(field, func(t *testing.T) {
			e := newEndpoint(t)
			project, _ := createProject(t, e)
			maps := engine.NewSourceMaps(e.Data)
			content := `{"` + field + `":"` + debugID + `",` + firstMap[1:]

			saved := saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/app.js", Content: []byte(content)})

			if saved.DebugID != debugID {
				t.Errorf("debug id = %q, want %q", saved.DebugID, debugID)
			}
		})
	}
}

func TestSourceMapWithAnotherDebugIDThanItsScriptIsRejected(t *testing.T) {
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	content := []byte(`{"debugId":"` + strings.ToUpper(debugID) + `",` + firstMap[1:])

	_, err := maps.Save(t.Context(), project.ID, engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: otherDebugID, Content: content})

	if !errors.Is(err, engine.ErrDebugIDMismatch) {
		t.Errorf("save = %v, want %v", err, engine.ErrDebugIDMismatch)
	}
	if _, err := maps.Find(t.Context(), project.ID, "1.0.0", "/app.js"); !errors.Is(err, engine.ErrSourceMapNotFound) {
		t.Errorf("find after the rejection = %v, want %v", err, engine.ErrSourceMapNotFound)
	}
	saveSourceMap(t, maps, project, engine.SourceMap{Release: "1.0.0", File: "/app.js", DebugID: debugID, Content: content})
}

func TestDebugIDIsTheSameWithAndWithoutDashes(t *testing.T) {
	const undashed = "85314830023F4CF1A267535F4E37BB17"
	e := newEndpoint(t)
	project, _ := createProject(t, e)
	maps := engine.NewSourceMaps(e.Data)
	content := []byte(`{"debugId":"` + undashed + `",` + firstMap[1:])

	saved := saveSourceMap(t, maps, project, engine.SourceMap{File: "/app.js", DebugID: debugID, Content: content})

	if saved.DebugID != debugID {
		t.Errorf("debug id = %q, want %q", saved.DebugID, debugID)
	}
	if got, err := maps.FindByDebugID(t.Context(), project.ID, undashed); err != nil || string(got.Content) != string(content) {
		t.Errorf("find by the undashed debug id = %q, %v; want the uploaded map", got.Content, err)
	}
}

func saveSourceMap(t *testing.T, maps *engine.SourceMaps, project engine.Project, m engine.SourceMap) engine.SourceMap {
	t.Helper()

	saved, err := maps.Save(t.Context(), project.ID, m)
	if err != nil {
		t.Fatalf("save source map: %v", err)
	}
	return saved
}

func assertSourceMap(t *testing.T, maps *engine.SourceMaps, project engine.Project, release, want string) {
	t.Helper()

	got, err := maps.Find(t.Context(), project.ID, release, "/app.js")
	if err != nil || string(got.Content) != want {
		t.Errorf("source map of %s = %q, %v; want %q", release, got.Content, err, want)
	}
}
