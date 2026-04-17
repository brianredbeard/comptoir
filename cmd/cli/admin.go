package main

import (
	"fmt"
	"os"
	"text/tabwriter"

	"github.com/spf13/cobra"
)

func adminCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "admin",
		Short: "Admin commands (requires admin access)",
	}

	cmd.AddCommand(adminProvidersCmd())
	cmd.AddCommand(adminUsersCmd())
	cmd.AddCommand(adminMCPCmd())

	return cmd
}

func adminProvidersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "providers",
		Short: "Manage model providers",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List model providers",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			var result struct {
				Providers []struct {
					ID        string `json:"id"`
					Name      string `json:"name"`
					Type      string `json:"type"`
					IsEnabled bool   `json:"is_enabled"`
				} `json:"providers"`
			}
			if err := client.doJSON("GET", "/admin/providers", nil, &result); err != nil {
				return fmt.Errorf("failed to list providers: %w", err)
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tNAME\tTYPE\tENABLED")
			for _, p := range result.Providers {
				fmt.Fprintf(w, "%s\t%s\t%s\t%v\n", p.ID, p.Name, p.Type, p.IsEnabled)
			}
			return w.Flush()
		},
	})
	return cmd
}

func adminUsersCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "users",
		Short: "Manage users",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List users",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			var result struct {
				Users []struct {
					ID          string `json:"id"`
					Email       string `json:"email"`
					DisplayName string `json:"display_name"`
					Status      string `json:"status"`
				} `json:"users"`
			}
			if err := client.doJSON("GET", "/admin/users", nil, &result); err != nil {
				return fmt.Errorf("failed to list users: %w", err)
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tEMAIL\tNAME\tSTATUS")
			for _, u := range result.Users {
				fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", u.ID, u.Email, u.DisplayName, u.Status)
			}
			return w.Flush()
		},
	})
	return cmd
}

func adminMCPCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "mcp",
		Short: "Manage MCP servers",
	}
	cmd.AddCommand(&cobra.Command{
		Use:   "list",
		Short: "List MCP server definitions",
		RunE: func(cmd *cobra.Command, args []string) error {
			client, err := NewAPIClient()
			if err != nil {
				return err
			}
			var result struct {
				Servers []struct {
					ID     string `json:"id"`
					Name   string `json:"name"`
					Status string `json:"status"`
				} `json:"servers"`
			}
			if err := client.doJSON("GET", "/mcp/servers", nil, &result); err != nil {
				return fmt.Errorf("failed to list MCP servers: %w", err)
			}
			w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
			fmt.Fprintln(w, "ID\tNAME\tSTATUS")
			for _, s := range result.Servers {
				fmt.Fprintf(w, "%s\t%s\t%s\n", s.ID, s.Name, s.Status)
			}
			return w.Flush()
		},
	})
	return cmd
}
