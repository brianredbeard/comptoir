package tools

import "testing"

func TestNormalizeToolID(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{
			name:     "bare function name",
			input:    "weather_lookup",
			expected: "weather_lookup",
		},
		{
			name:     "provider-prefixed",
			input:    "openai:get_weather",
			expected: "openai:get_weather",
		},
		{
			name:     "empty string",
			input:    "",
			expected: "",
		},
		{
			name:     "special characters preserved",
			input:    "search-tool_v2.0",
			expected: "search-tool_v2.0",
		},
		{
			name:     "uppercase converted to lowercase",
			input:    "WeatherLookup",
			expected: "weatherlookup",
		},
		{
			name:     "mixed case provider prefix",
			input:    "OpenAI:GetWeather",
			expected: "openai:getweather",
		},
		{
			name:     "whitespace trimmed",
			input:    "  weather_lookup  ",
			expected: "weather_lookup",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := NormalizeToolID(tt.input)
			if result != tt.expected {
				t.Errorf("expected %q, got %q", tt.expected, result)
			}
		})
	}
}
