package main

import (
	"fmt"
	"os"
	"text/tabwriter"
	"time"

	"github.com/spf13/cobra"
)

func conversationsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:     "conversations",
		Aliases: []string{"conv"},
		Short:   "Manage conversations",
	}

	cmd.AddCommand(conversationsListCmd())

	return cmd
}

func conversationsListCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "list",
		Short: "List conversations",
		RunE:  runConversationsList,
	}
}

func runConversationsList(cmd *cobra.Command, args []string) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	var result struct {
		Conversations []struct {
			ID        string    `json:"id"`
			Title     string    `json:"title"`
			ModelID   string    `json:"model_id"`
			UpdatedAt time.Time `json:"updated_at"`
		} `json:"conversations"`
	}

	if err := client.doJSON("GET", "/conversations", nil, &result); err != nil {
		return fmt.Errorf("failed to list conversations: %w", err)
	}

	if len(result.Conversations) == 0 {
		fmt.Println("No conversations found.")
		return nil
	}

	w := tabwriter.NewWriter(os.Stdout, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tTITLE\tMODEL\tUPDATED")
	for _, c := range result.Conversations {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n",
			c.ID,
			truncate(c.Title, 40),
			c.ModelID,
			c.UpdatedAt.Format("2006-01-02 15:04"),
		)
	}
	w.Flush()

	return nil
}
