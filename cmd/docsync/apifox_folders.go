package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/spf13/cobra"
	"github.com/tangchengxiang666/DocSync/internal/adapter/apifox"
)

func newApifoxFolders() *cobra.Command {
	var projectID, token, baseURL string
	var moduleID int
	cmd := &cobra.Command{
		Use:          "apifox-folders",
		Short:        "List existing Apifox endpoint and schema folders (JSON)",
		Hidden:       true,
		SilenceUsage: true,
		RunE: func(cmd *cobra.Command, args []string) error {
			if projectID == "" {
				return fmt.Errorf("--apifox-project is required")
			}
			c := &apifox.Client{
				ProjectID: projectID,
				ModuleID:  moduleID,
				Token:     token,
				BaseURL:   baseURL,
			}
			folders, err := c.ListFolders(context.Background())
			if err != nil {
				return err
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(folders)
		},
	}
	cmd.Flags().StringVar(&projectID, "apifox-project", "", "Apifox project id")
	cmd.Flags().IntVar(&moduleID, "apifox-module", 0, "Apifox module id")
	cmd.Flags().StringVar(&token, "apifox-token", "", "Apifox access token")
	cmd.Flags().StringVar(&baseURL, "apifox-base-url", "", "Apifox API base URL")
	return cmd
}
