package openai

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/api"
)

// TestGolden validates that the protocol package reproduces the exact output captured in golden fixtures.
func TestGolden(t *testing.T) {
	testdataDir := "testdata"

	t.Run("error responses", func(t *testing.T) {
		cases := []struct {
			status   int
			message  string
			filename string
		}{
			{http.StatusBadRequest, "Test error for status 400", "error_400.json"},
			{http.StatusUnauthorized, "Test error for status 401", "error_401.json"},
			{http.StatusPaymentRequired, "Test error for status 402", "error_402.json"},
			{http.StatusFailedDependency, "Test error for status 424", "error_424.json"},
			{http.StatusInternalServerError, "Test error for status 500", "error_500.json"},
			{http.StatusBadGateway, "Test error for status 502", "error_502.json"},
			{http.StatusServiceUnavailable, "Test error for status 503", "error_503.json"},
		}

		for _, tc := range cases {
			t.Run(tc.filename, func(t *testing.T) {
				w := httptest.NewRecorder()
				WriteError(w, tc.status, tc.message)

				golden := readGoldenFile(t, testdataDir, tc.filename)
				got := w.Body.Bytes()

				compareJSON(t, got, golden)
			})
		}
	})

	t.Run("streaming output", func(t *testing.T) {
		w := httptest.NewRecorder()
		writer, err := NewSSEWriter(w)
		if err != nil {
			t.Fatalf("NewSSEWriter: %v", err)
		}

		// Write chunks matching the captured fixture (using providers.ChatCompletionChunk)
		chunks := []providers.ChatCompletionChunk{
			{
				ID:     "chatcmpl-456",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Role: "assistant", Content: "Hello"}, FinishReason: ""},
				},
			},
			{
				ID:     "chatcmpl-456",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{Content: " world"}, FinishReason: ""},
				},
			},
			{
				ID:     "chatcmpl-456",
				Object: "chat.completion.chunk",
				Model:  "test-model",
				Choices: []providers.ChunkChoice{
					{Index: 0, Delta: providers.ChunkDelta{}, FinishReason: "stop"},
				},
				Usage: &providers.Usage{PromptTokens: 5, CompletionTokens: 3, TotalTokens: 8},
			},
		}

		for _, chunk := range chunks {
			if err := writer.WriteChunk(chunk); err != nil {
				t.Fatalf("WriteChunk: %v", err)
			}
		}

		if err := writer.WriteDone(); err != nil {
			t.Fatalf("WriteDone: %v", err)
		}

		golden := readGoldenFile(t, testdataDir, "streaming_output.txt")
		got := w.Body.Bytes()

		if string(got) != string(golden) {
			t.Errorf("streaming output mismatch:\ngot:\n%s\n\nwant:\n%s", got, golden)
		}
	})

	t.Run("models list", func(t *testing.T) {
		models := []Model{
			{ID: "gemini/models/gemini-2.5-flash", Object: "model", Created: 0, OwnedBy: "gemini"},
			{ID: "ramalama/tinyllama:latest", Object: "model", Created: 0, OwnedBy: "ramalama"},
		}

		resp := ModelListResponse{
			Object: "list",
			Data:   models,
		}

		w := httptest.NewRecorder()
		WriteJSON(w, http.StatusOK, resp)

		golden := readGoldenFile(t, testdataDir, "models_list.json")
		got := w.Body.Bytes()

		compareJSON(t, got, golden)
	})

	t.Run("error rewriter middleware", func(t *testing.T) {
		// Handler that writes internal error format
		handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			api.WriteError(w, http.StatusUnauthorized, "UNAUTHORIZED", "no session or token")
		})

		wrapped := ErrorRewriterMiddleware(handler)

		req := httptest.NewRequest(http.MethodGet, "/test", nil)
		w := httptest.NewRecorder()

		wrapped.ServeHTTP(w, req)

		golden := readGoldenFile(t, testdataDir, "error_rewriter_401.json")
		got := w.Body.Bytes()

		compareJSON(t, got, golden)
	})
}

func readGoldenFile(t *testing.T, dir, filename string) []byte {
	t.Helper()
	path := filepath.Join(dir, filename)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read golden file %s: %v", filename, err)
	}
	return data
}

func compareJSON(t *testing.T, got, want []byte) {
	t.Helper()

	var gotJSON, wantJSON interface{}
	if err := json.Unmarshal(got, &gotJSON); err != nil {
		t.Fatalf("unmarshal got: %v", err)
	}
	if err := json.Unmarshal(want, &wantJSON); err != nil {
		t.Fatalf("unmarshal want: %v", err)
	}

	// Re-marshal for normalized comparison
	gotNorm, _ := json.Marshal(gotJSON)
	wantNorm, _ := json.Marshal(wantJSON)

	if string(gotNorm) != string(wantNorm) {
		t.Errorf("JSON mismatch:\ngot:  %s\nwant: %s", gotNorm, wantNorm)
	}
}
