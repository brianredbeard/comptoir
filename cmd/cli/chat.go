package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func chatCmd() *cobra.Command {
	var model string

	cmd := &cobra.Command{
		Use:   "chat [message]",
		Short: "Send a chat message and stream the response",
		Long:  "Creates a new conversation (or uses existing) and streams the AI response to stdout.",
		Args:  cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			return runChat(strings.Join(args, " "), model)
		},
	}

	cmd.Flags().StringVar(&model, "model", "default", "Model to use for the conversation")

	return cmd
}

func runChat(message, model string) error {
	client, err := NewAPIClient()
	if err != nil {
		return err
	}

	// Create a new conversation
	var conv struct {
		ID string `json:"id"`
	}
	err = client.doJSON("POST", "/conversations", map[string]string{
		"title":    truncate(message, 50),
		"model_id": model,
	}, &conv)
	if err != nil {
		return fmt.Errorf("failed to create conversation: %w", err)
	}

	// Send message with SSE streaming
	req, err := http.NewRequest("POST",
		client.baseURL+"/api/v1/conversations/"+conv.ID+"/messages",
		strings.NewReader(fmt.Sprintf(`{"content":%q}`, message)),
	)
	if err != nil {
		return err
	}

	req.Header.Set("Authorization", "Bearer "+client.token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")

	resp, err := client.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send message: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("server error %d: %s", resp.StatusCode, string(body))
	}

	// Read SSE stream
	scanner := bufio.NewScanner(resp.Body)
	var eventType string

	for scanner.Scan() {
		line := scanner.Text()

		if strings.HasPrefix(line, "event: ") {
			eventType = strings.TrimPrefix(line, "event: ")
			continue
		}

		if strings.HasPrefix(line, "data: ") {
			data := strings.TrimPrefix(line, "data: ")

			switch eventType {
			case "token":
				var token struct {
					Content string `json:"content"`
				}
				if err := json.Unmarshal([]byte(data), &token); err == nil {
					fmt.Print(token.Content)
				}

			case "done":
				fmt.Println() // newline after streamed content

			case "error":
				var errEvt struct {
					Code    string `json:"code"`
					Message string `json:"message"`
				}
				if err := json.Unmarshal([]byte(data), &errEvt); err == nil {
					return fmt.Errorf("stream error [%s]: %s", errEvt.Code, errEvt.Message)
				}
			}

			eventType = ""
		}
	}

	if err := scanner.Err(); err != nil {
		return fmt.Errorf("stream read error: %w", err)
	}

	return nil
}

func truncate(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen-3] + "..."
}

// Interactive chat mode (reads from stdin)
func runInteractiveChat(model string) error {
	fmt.Println("Interactive chat (Ctrl+D to exit)")
	scanner := bufio.NewScanner(os.Stdin)
	for {
		fmt.Print("\n> ")
		if !scanner.Scan() {
			break
		}
		msg := strings.TrimSpace(scanner.Text())
		if msg == "" {
			continue
		}
		if err := runChat(msg, model); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %s\n", err)
		}
	}
	return nil
}
