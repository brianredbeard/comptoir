package tools

import "strings"

// NormalizeToolID converts a tool name to canonical form for SpiceDB lookups.
// Lowercases the name and trims whitespace. Preserves provider prefixes (e.g., "openai:get_weather").
func NormalizeToolID(name string) string {
	// Trim whitespace
	name = strings.TrimSpace(name)
	// Lowercase for consistent matching
	return strings.ToLower(name)
}
