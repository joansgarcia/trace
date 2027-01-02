package cmd

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strings"
	"time"

	"github.com/spf13/cobra"
)

const (
	sourceMapUploadTimeout = 15 * time.Minute
	maxUploadResponse      = 64 << 10
)

var (
	scriptMapPattern = regexp.MustCompile(`\.[cm]?js\.map$`)
	debugIDPattern   = regexp.MustCompile(`(?m)^//# debugId=([0-9a-fA-F-]+)\s*$`)
)

type sourceMapOutput struct {
	Release string `json:"release"`
	File    string `json:"file"`
	DebugID string `json:"debug_id"`
}

type sourceMapListOutput struct {
	SourceMaps []sourceMapOutput `json:"source_maps"`
}

type sourceMapUploader struct {
	client    *http.Client
	endpoint  *url.URL
	token     string
	release   string
	urlPrefix string
	build     fs.FS
}

func (u *sourceMapUploader) uploadAll(ctx context.Context) ([]sourceMapOutput, error) {
	names, err := findSourceMaps(u.build)
	if err != nil {
		return nil, err
	}
	if len(names) == 0 {
		return nil, errors.New("no source maps (*.js.map, *.mjs.map or *.cjs.map) in the build directory")
	}
	var stored []sourceMapOutput
	for _, name := range names {
		saved, err := u.upload(ctx, name)
		if err != nil {
			return stored, fmt.Errorf("upload %s: %w", name, err)
		}
		stored = append(stored, saved)
	}
	return stored, nil
}

func (u *sourceMapUploader) upload(ctx context.Context, name string) (sourceMapOutput, error) {
	script := strings.TrimSuffix(name, ".map")
	debugID, err := readDebugID(u.build, script)
	if err != nil {
		return sourceMapOutput{}, err
	}
	file, err := u.build.Open(name)
	if err != nil {
		return sourceMapOutput{}, err
	}
	defer func() { _ = file.Close() }()
	info, err := file.Stat()
	if err != nil {
		return sourceMapOutput{}, err
	}

	endpoint := *u.endpoint
	endpoint.RawQuery = url.Values{
		"release":  {u.release},
		"file":     {strings.TrimSuffix(u.urlPrefix, "/") + "/" + (&url.URL{Path: script}).EscapedPath()},
		"debug_id": {debugID},
	}.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint.String(), file)
	if err != nil {
		return sourceMapOutput{}, err
	}
	req.ContentLength = info.Size()
	req.Header.Set("Authorization", "Bearer "+u.token)
	req.Header.Set("Content-Type", "application/json")
	// Without it, an early rejection of a large body can close the connection before its reason is read.
	req.Header.Set("Expect", "100-continue")

	res, err := u.client.Do(req)
	if err != nil {
		return sourceMapOutput{}, err
	}
	defer func() { _ = res.Body.Close() }()
	return decodeUploadResponse(res)
}

func newSourceMap() *cobra.Command {
	sourceMap := &cobra.Command{
		Use:   "source-map",
		Short: "Upload the source maps of a Project",
	}

	sourceMap.AddCommand(newSourceMapUpload())

	return sourceMap
}

func newSourceMapUpload() *cobra.Command {
	var (
		server    string
		token     string
		release   string
		urlPrefix string
		asJSON    bool
	)

	upload := &cobra.Command{
		Use:   "upload <project-slug> <build-directory>",
		Short: "Upload every JavaScript source map of a build directory to a running server",
		Args:  requireArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := requireFlag(cmd, "url", server); err != nil {
				return err
			}
			if err := requireFlag(cmd, "upload-token", token); err != nil {
				return err
			}
			base, err := url.Parse(server)
			if err != nil {
				return fmt.Errorf("invalid --url: %w", err)
			}
			uploader := &sourceMapUploader{
				client:    newUploadClient(),
				endpoint:  base.JoinPath("api", "projects", url.PathEscape(args[0]), "source-maps"),
				token:     token,
				release:   release,
				urlPrefix: urlPrefix,
				build:     os.DirFS(args[1]),
			}

			stored, err := uploader.uploadAll(cmd.Context())
			if len(stored) == 0 && err != nil {
				return err
			}
			return errors.Join(err, printSourceMaps(cmd.OutOrStdout(), stored, asJSON))
		},
	}

	upload.Flags().StringVar(&server, "url", "", "URL of the Trace server")
	upload.Flags().StringVar(&token, "upload-token", "", "Upload Token of the Project; prefer the environment variable, which keeps it out of the process list")
	upload.Flags().StringVar(&release, "release", "", "Release the source maps belong to, as the SDK reports it; required for a source map without a debug id")
	upload.Flags().StringVar(&urlPrefix, "url-prefix", "/", "URL or path the build directory is served from")
	addJSONFlag(upload.Flags(), &asJSON)

	return upload
}

func printSourceMaps(w io.Writer, stored []sourceMapOutput, asJSON bool) error {
	if asJSON {
		return printJSON(w, sourceMapListOutput{SourceMaps: stored})
	}
	rows := make([][]string, len(stored))
	for i, m := range stored {
		rows[i] = []string{m.File, cmp.Or(m.DebugID, "-")}
	}
	return printTable(w, []string{"FILE", "DEBUG ID"}, rows)
}

func newUploadClient() *http.Client {
	return &http.Client{
		Timeout: sourceMapUploadTimeout,
		// Following a 301 or 302 would turn the PUT into a GET.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}

func findSourceMaps(build fs.FS) ([]string, error) {
	var names []string
	err := fs.WalkDir(build, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() && scriptMapPattern.MatchString(path.Base(name)) {
			names = append(names, name)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("read the build directory: %w", err)
	}
	return names, nil
}

func readDebugID(build fs.FS, script string) (string, error) {
	content, err := fs.ReadFile(build, script)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	matches := debugIDPattern.FindAllSubmatch(content, -1)
	if len(matches) == 0 {
		return "", nil
	}
	return string(matches[len(matches)-1][1]), nil
}

func decodeUploadResponse(res *http.Response) (sourceMapOutput, error) {
	if location := res.Header.Get("Location"); location != "" {
		return sourceMapOutput{}, fmt.Errorf("the server redirects to %s: use its final address in --url", location)
	}
	var body struct {
		SourceMap *sourceMapOutput `json:"source_map"`
		Error     struct {
			Message string `json:"message"`
			Details []struct {
				Field string `json:"field"`
				Code  string `json:"code"`
			} `json:"details"`
		} `json:"error"`
	}
	err := json.NewDecoder(io.LimitReader(res.Body, maxUploadResponse)).Decode(&body)
	switch {
	case res.StatusCode == http.StatusOK && err == nil && body.SourceMap != nil:
		return *body.SourceMap, nil
	case res.StatusCode == http.StatusOK || err != nil || body.Error.Message == "":
		return sourceMapOutput{}, fmt.Errorf("unexpected answer from the server: %s", res.Status)
	}
	message := body.Error.Message
	for _, detail := range body.Error.Details {
		message += fmt.Sprintf("; %s: %s", detail.Field, detail.Code)
	}
	return sourceMapOutput{}, errors.New(message)
}
