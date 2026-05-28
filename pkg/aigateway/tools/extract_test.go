package tools

import (
	"errors"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
)

func TestExtractToolIDsFromParams(t *testing.T) {
	t.Run("valid tools", func(t *testing.T) {
		tools := []providers.Tool{
			{Type: "function", Function: providers.Function{Name: "weather_lookup"}},
			{Type: "function", Function: providers.Function{Name: "calculator"}},
		}
		result, err := ExtractToolIDsFromParams(tools)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(result) != 2 {
			t.Fatalf("expected 2 tools, got %d", len(result))
		}
		if result[0] != "weather_lookup" || result[1] != "calculator" {
			t.Errorf("unexpected result: %v", result)
		}
	})

	t.Run("empty slice", func(t *testing.T) {
		result, err := ExtractToolIDsFromParams([]providers.Tool{})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != nil {
			t.Errorf("expected nil for empty slice, got %v", result)
		}
	})

	t.Run("nil slice", func(t *testing.T) {
		result, err := ExtractToolIDsFromParams(nil)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if result != nil {
			t.Errorf("expected nil for nil slice, got %v", result)
		}
	})

	t.Run("mixed case normalized", func(t *testing.T) {
		tools := []providers.Tool{
			{Type: "function", Function: providers.Function{Name: "WeatherLookup"}},
		}
		result, err := ExtractToolIDsFromParams(tools)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(result) != 1 || result[0] != "weatherlookup" {
			t.Errorf("expected normalized name, got %v", result)
		}
	})

	t.Run("exceeding 50-tool cap returns error", func(t *testing.T) {
		tools := make([]providers.Tool, 55)
		for i := 0; i < 55; i++ {
			tools[i] = providers.Tool{
				Type:     "function",
				Function: providers.Function{Name: "tool_" + string(rune('a'+i%26))},
			}
		}
		result, err := ExtractToolIDsFromParams(tools)
		if err == nil {
			t.Fatal("expected error for >50 tools, got nil")
		}
		if !errors.Is(err, ErrTooManyTools) {
			t.Errorf("expected ErrTooManyTools, got %v", err)
		}
		if result != nil {
			t.Errorf("expected nil result on error, got %v", result)
		}
	})

	t.Run("exactly 50 tools succeeds", func(t *testing.T) {
		tools := make([]providers.Tool, 50)
		for i := 0; i < 50; i++ {
			tools[i] = providers.Tool{
				Type:     "function",
				Function: providers.Function{Name: "tool_" + string(rune('a'+i%26))},
			}
		}
		result, err := ExtractToolIDsFromParams(tools)
		if err != nil {
			t.Fatalf("expected nil error for exactly 50 tools, got %v", err)
		}
		if len(result) != 50 {
			t.Errorf("expected 50 results, got %d", len(result))
		}
	})

	t.Run("empty function name returns error", func(t *testing.T) {
		tools := []providers.Tool{
			{Type: "function", Function: providers.Function{Name: "valid_tool"}},
			{Type: "function", Function: providers.Function{Name: ""}},
		}
		result, err := ExtractToolIDsFromParams(tools)
		if err == nil {
			t.Fatal("expected error for empty function name, got nil")
		}
		if !errors.Is(err, ErrEmptyToolName) {
			t.Errorf("expected ErrEmptyToolName, got %v", err)
		}
		if result != nil {
			t.Errorf("expected nil result on error, got %v", result)
		}
	})

}
