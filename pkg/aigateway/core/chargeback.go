package core

import (
	"fmt"
	"regexp"
)

var chargebackTagRegex = regexp.MustCompile(`^[a-zA-Z0-9:._/-]+$`)

// ValidateChargebackTags validates chargeback tags from X-Chargeback-Tags header.
// Returns error if validation fails (400 Bad Request).
// Rules:
// - Max 20 tags per request
// - Max 128 characters per tag
// - Allowed characters: alphanumeric, colon, dash, underscore, dot, slash
func ValidateChargebackTags(tags []string) error {
	if len(tags) > 20 {
		return fmt.Errorf("too many chargeback tags (max 20, got %d)", len(tags))
	}

	for i, tag := range tags {
		if len(tag) > 128 {
			return fmt.Errorf("chargeback tag %d exceeds 128 characters (got %d)", i, len(tag))
		}
		if tag == "" {
			return fmt.Errorf("chargeback tag %d is empty", i)
		}
		if !chargebackTagRegex.MatchString(tag) {
			return fmt.Errorf("chargeback tag %d contains invalid characters (allowed: a-zA-Z0-9:._/-): %q", i, tag)
		}
	}

	return nil
}
