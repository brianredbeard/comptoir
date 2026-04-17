package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"
)

var (
	serverURL string
)

func main() {
	rootCmd := &cobra.Command{
		Use:   "chatui",
		Short: "Chat Platform CLI",
		Long:  "Command-line interface for the Chat Platform.",
	}

	rootCmd.PersistentFlags().StringVar(&serverURL, "server", getEnvOrDefault("CHATUI_SERVER_URL", "http://localhost:8080"), "API server URL")

	rootCmd.AddCommand(loginCmd())
	rootCmd.AddCommand(chatCmd())
	rootCmd.AddCommand(conversationsCmd())
	rootCmd.AddCommand(adminCmd())

	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func getEnvOrDefault(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}
