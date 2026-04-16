package mockprovider

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"time"
)

// Server is a mock OpenAI-compatible API server for E2E testing
type Server struct {
	listener net.Listener
	server   *http.Server
}

// Start creates and starts a mock provider on a random port
func Start() (*Server, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", handleChatCompletions)
	mux.HandleFunc("/v1/models", handleModels)

	srv := &http.Server{Handler: mux}
	go srv.Serve(listener)

	return &Server{listener: listener, server: srv}, nil
}

// Addr returns the server address
func (s *Server) Addr() string {
	return fmt.Sprintf("http://127.0.0.1:%d", s.listener.Addr().(*net.TCPAddr).Port)
}

// Close stops the mock server
func (s *Server) Close() {
	s.server.Close()
}

func handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Stream bool `json:"stream"`
	}
	json.NewDecoder(r.Body).Decode(&req)

	if req.Stream {
		handleStreamingChat(w, r)
		return
	}

	// Non-streaming response
	json.NewEncoder(w).Encode(map[string]interface{}{
		"id":    "mock-1",
		"model": "mock-model",
		"choices": []map[string]interface{}{
			{
				"message":       map[string]string{"role": "assistant", "content": "Hello from mock provider!"},
				"finish_reason": "stop",
			},
		},
		"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
	})
}

func handleStreamingChat(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming not supported", 500)
		return
	}

	tokens := []string{"Hello", " from", " mock", " provider", "!"}

	for _, token := range tokens {
		chunk := map[string]interface{}{
			"id":    "mock-1",
			"model": "mock-model",
			"choices": []map[string]interface{}{
				{"delta": map[string]string{"content": token}, "finish_reason": nil},
			},
		}
		data, _ := json.Marshal(chunk)
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
		time.Sleep(10 * time.Millisecond)
	}

	// Final chunk
	final := map[string]interface{}{
		"id":    "mock-1",
		"model": "mock-model",
		"choices": []map[string]interface{}{
			{"delta": map[string]string{}, "finish_reason": "stop"},
		},
		"usage": map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
	}
	data, _ := json.Marshal(final)
	fmt.Fprintf(w, "data: %s\n\n", data)
	fmt.Fprintf(w, "data: [DONE]\n\n")
	flusher.Flush()
}

func handleModels(w http.ResponseWriter, r *http.Request) {
	json.NewEncoder(w).Encode(map[string]interface{}{
		"data": []map[string]interface{}{
			{"id": "mock-model", "object": "model", "owned_by": "mock"},
		},
	})
}
