package cmd

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/spf13/cobra"

	"github.com/joansgarcia/trace/core/engine"
)

type uploadTokenOutput struct {
	Token     string    `json:"token"`
	CreatedAt time.Time `json:"created_at"`
}

type issueUploadToken func(tokens *engine.UploadTokens, ctx context.Context, projectID string) (engine.UploadToken, error)

func newUploadToken() *cobra.Command {
	uploadToken := &cobra.Command{
		Use:   "upload-token",
		Short: "Create, rotate and revoke the Upload Token of a Project",
	}

	uploadToken.AddCommand(
		newUploadTokenIssue("create", "Create the Upload Token of a Project and print it, once", (*engine.UploadTokens).Create),
		newUploadTokenIssue("rotate", "Replace the Upload Token of a Project and print the new one, once; the old one stops working", (*engine.UploadTokens).Rotate),
		newUploadTokenRevoke(),
	)

	return uploadToken
}

func newUploadTokenIssue(name, short string, issue issueUploadToken) *cobra.Command {
	var (
		dir    string
		asJSON bool
	)

	command := &cobra.Command{
		Use:   name + " <project-slug>",
		Short: short,
		Args:  requireOneArg,
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			s, err := openMigratedDir(cmd.Context(), dir)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, s.Close()) }()

			project, err := findProject(cmd.Context(), engine.NewProjects(s.Data), args[0])
			if err != nil {
				return err
			}
			token, err := issue(engine.NewUploadTokens(s.Data), cmd.Context(), project.ID)
			if err != nil {
				return err
			}
			if asJSON {
				return printJSON(cmd.OutOrStdout(), uploadTokenOutput{Token: token.Token, CreatedAt: token.CreatedAt})
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), token.Token)
			return err
		},
	}

	addDirFlag(command.Flags(), &dir)
	addJSONFlag(command.Flags(), &asJSON)

	return command
}

func newUploadTokenRevoke() *cobra.Command {
	var dir string

	revoke := &cobra.Command{
		Use:   "revoke <project-slug>",
		Short: "Revoke the Upload Token of a Project",
		Args:  requireOneArg,
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			s, err := openMigratedDir(cmd.Context(), dir)
			if err != nil {
				return err
			}
			defer func() { err = errors.Join(err, s.Close()) }()

			project, err := findProject(cmd.Context(), engine.NewProjects(s.Data), args[0])
			if err != nil {
				return err
			}
			if err := engine.NewUploadTokens(s.Data).Revoke(cmd.Context(), project.ID); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "upload token of %s revoked\n", project.Slug)
			return err
		},
	}

	addDirFlag(revoke.Flags(), &dir)

	return revoke
}
