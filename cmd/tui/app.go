package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

var (
	titleStyle    = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("205"))
	infoStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("241"))
	errorStyle    = lipgloss.NewStyle().Foreground(lipgloss.Color("196"))
	selectedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("42"))
	userStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("39"))
	aiStyle       = lipgloss.NewStyle().Foreground(lipgloss.Color("42"))
)

type viewState int

const (
	viewLogin viewState = iota
	viewConversations
	viewChat
)

type conversation struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type message struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

type model struct {
	view          viewState
	serverURL     string
	token         string
	conversations []conversation
	messages      []message
	activeConvID  string
	selectedIndex int
	inputText     string
	status        string
	err           error
	width, height int
}

func newApp() model {
	serverURL := os.Getenv("CHATUI_SERVER_URL")
	if serverURL == "" {
		serverURL = "http://localhost:8080"
	}

	// Try to load existing token from CLI token storage
	token := ""
	home, _ := os.UserHomeDir()
	tokenFile := home + "/.config/chatui/tokens.json"
	if data, err := os.ReadFile(tokenFile); err == nil {
		var stored struct {
			AccessToken string    `json:"access_token"`
			ExpiresAt   time.Time `json:"expires_at"`
		}
		if json.Unmarshal(data, &stored) == nil && time.Now().Before(stored.ExpiresAt) {
			token = stored.AccessToken
		}
	}

	return model{
		view:      viewLogin,
		serverURL: serverURL,
		token:     token,
		status:    "Chat Platform TUI",
	}
}

func (m model) Init() tea.Cmd {
	if m.token != "" {
		return m.loadConversations
	}
	return nil
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.KeyMsg:
		switch msg.String() {
		case "ctrl+c", "q":
			return m, tea.Quit
		}

		switch m.view {
		case viewLogin:
			return m.updateLogin(msg)
		case viewConversations:
			return m.updateConversations(msg)
		case viewChat:
			return m.updateChat(msg)
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case conversationsMsg:
		m.conversations = msg.convs
		m.view = viewConversations
		m.status = fmt.Sprintf("%d conversations", len(m.conversations))

	case messagesMsg:
		m.messages = msg.msgs
		m.view = viewChat

	case errMsg:
		m.err = msg.err
		m.status = errorStyle.Render(msg.err.Error())
	}

	return m, nil
}

func (m model) View() string {
	switch m.view {
	case viewLogin:
		return m.viewLoginScreen()
	case viewConversations:
		return m.viewConversationsScreen()
	case viewChat:
		return m.viewChatScreen()
	}
	return ""
}

// Login view
func (m model) viewLoginScreen() string {
	if m.token != "" {
		return titleStyle.Render("Chat Platform TUI") + "\n\nLoading..."
	}
	return titleStyle.Render("Chat Platform TUI") + "\n\n" +
		infoStyle.Render("Not logged in. Run 'chatui login' first, then restart the TUI.") + "\n\n" +
		infoStyle.Render("Press q to quit")
}

func (m model) updateLogin(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	return m, nil
}

// Conversations view
func (m model) viewConversationsScreen() string {
	s := titleStyle.Render("Conversations") + "\n\n"

	if len(m.conversations) == 0 {
		s += infoStyle.Render("No conversations. Press 'n' to create one.") + "\n"
	} else {
		for i, c := range m.conversations {
			title := c.Title
			if title == "" {
				title = "Untitled"
			}
			if i == m.selectedIndex {
				s += selectedStyle.Render("▸ "+title) + "\n"
			} else {
				s += "  " + title + "\n"
			}
		}
	}

	s += "\n" + infoStyle.Render("↑↓ navigate • enter select • n new • q quit")
	return s
}

func (m model) updateConversations(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if m.selectedIndex > 0 {
			m.selectedIndex--
		}
	case "down", "j":
		if m.selectedIndex < len(m.conversations)-1 {
			m.selectedIndex++
		}
	case "enter":
		if len(m.conversations) > 0 {
			m.activeConvID = m.conversations[m.selectedIndex].ID
			return m, m.loadMessages
		}
	case "n":
		return m, m.createConversation
	}
	return m, nil
}

// Chat view
func (m model) viewChatScreen() string {
	s := titleStyle.Render("Chat") + " " + infoStyle.Render("(esc to go back)") + "\n\n"

	for _, msg := range m.messages {
		switch msg.Role {
		case "user":
			s += userStyle.Render("You: ") + msg.Content + "\n"
		case "assistant":
			s += aiStyle.Render("AI: ") + msg.Content + "\n"
		}
	}

	s += "\n" + infoStyle.Render("esc back • q quit")
	return s
}

func (m model) updateChat(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.view = viewConversations
		m.messages = nil
	}
	return m, nil
}

// API helpers
type conversationsMsg struct{ convs []conversation }
type messagesMsg struct{ msgs []message }
type errMsg struct{ err error }

func (m model) loadConversations() tea.Msg {
	resp, err := m.apiGet("/api/v1/conversations")
	if err != nil {
		return errMsg{err}
	}
	var result struct {
		Conversations []conversation `json:"conversations"`
	}
	json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()
	return conversationsMsg{result.Conversations}
}

func (m model) loadMessages() tea.Msg {
	resp, err := m.apiGet("/api/v1/conversations/" + m.activeConvID + "/messages")
	if err != nil {
		return errMsg{err}
	}
	var result struct {
		Messages []message `json:"messages"`
	}
	json.NewDecoder(resp.Body).Decode(&result)
	resp.Body.Close()
	return messagesMsg{result.Messages}
}

func (m model) createConversation() tea.Msg {
	body := `{"title":"New Chat","model_id":"default"}`
	req, _ := http.NewRequest("POST", m.serverURL+"/api/v1/conversations", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+m.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return errMsg{err}
	}
	resp.Body.Close()
	return m.loadConversations()
}

func (m model) apiGet(path string) (*http.Response, error) {
	req, _ := http.NewRequest("GET", m.serverURL+path, nil)
	req.Header.Set("Authorization", "Bearer "+m.token)
	resp, err := (&http.Client{Timeout: 10 * time.Second}).Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		return nil, fmt.Errorf("API error %d: %s", resp.StatusCode, string(body))
	}
	return resp, nil
}
