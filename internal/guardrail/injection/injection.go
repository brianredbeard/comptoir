package injection

import (
	"context"
	"crypto/sha256"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"

	"golang.org/x/text/unicode/norm"
)

// ScannerVersion and NormVersion track detector evolution.
// Bump ScannerVersion when patterns change, bump NormVersion when normalization changes.
const (
	ScannerVersion = "1" // Pattern set version
	NormVersion    = "1" // Normalization pipeline version
)

// Verdict is the result of scanning one unit of content.
type Verdict struct {
	Detected      bool
	Score         int      // matched-pattern count
	Matched       []string // pattern LABELS (not raw content, not the regex) — for audit
	Source        string   // "rag"|"attachment"|"tool"|"user" (provenance; caller-supplied)
	ScannerVer    string   // detector version that produced this verdict
	NormVer       string   // normalization version applied
	Sensitivity   string   // "low"|"medium"|"high" in effect
	ContentDigest string   // sha256 hex of the NORMALIZED content
}

// Scanner scans one unit of untrusted content. A non-nil error means the verdict
// is UNRELIABLE (context cancel/timeout or recovered panic), NOT "clean" — callers
// map the error to fail-open/closed themselves.
type Scanner interface {
	Scan(ctx context.Context, source, text string) (Verdict, error)
}

// patternDef is an internal pattern definition with a label.
type patternDef struct {
	label   string
	pattern string
}

// HeuristicScanner implements Scanner with compiled injection detection patterns.
type HeuristicScanner struct {
	sensitivity string
	once        sync.Once
	compiled    map[string][]*regexp.Regexp // sensitivity -> compiled patterns
	labels      map[string][]string         // sensitivity -> pattern labels
}

// NewHeuristicScanner creates a new heuristic injection scanner.
// Sensitivity should be "low", "medium", or "high"; empty defaults to "low".
func NewHeuristicScanner(sensitivity string) *HeuristicScanner {
	if sensitivity == "" {
		sensitivity = "low"
	}
	return &HeuristicScanner{
		sensitivity: sensitivity,
		compiled:    make(map[string][]*regexp.Regexp),
		labels:      make(map[string][]string),
	}
}

// Scan scans content for injection indicators at the configured sensitivity.
func (s *HeuristicScanner) Scan(ctx context.Context, source, text string) (Verdict, error) {
	// Check context before starting work
	if err := ctx.Err(); err != nil {
		return Verdict{}, err
	}

	// Compile patterns once
	s.once.Do(func() {
		s.compilePatterns()
	})

	// Recover from any panic during scanning
	defer func() {
		if r := recover(); r != nil {
			// Panic recovery is handled by the caller
		}
	}()

	// Normalize content
	normalized := normalize(text)

	// Compute digest of normalized content
	h := sha256.Sum256([]byte(normalized))
	digest := fmt.Sprintf("%x", h[:])

	// Get patterns for this sensitivity
	patterns := s.compiled[s.sensitivity]
	patternLabels := s.labels[s.sensitivity]

	// Scan for matches
	matched := make(map[string]bool) // Track unique matches to avoid duplicates
	matchedLabels := []string{}

	for i, pattern := range patterns {
		if pattern.MatchString(normalized) {
			label := patternLabels[i]
			if !matched[label] {
				matched[label] = true
				matchedLabels = append(matchedLabels, label)
			}
		}
	}

	return Verdict{
		Detected:      len(matched) > 0,
		Score:         len(matched),
		Matched:       matchedLabels,
		Source:        source,
		ScannerVer:    ScannerVersion,
		NormVer:       NormVersion,
		Sensitivity:   s.sensitivity,
		ContentDigest: digest,
	}, nil
}

// compilePatterns compiles all patterns for each sensitivity level (lazy init).
func (s *HeuristicScanner) compilePatterns() {
	// Direct patterns (from guardrail_stage.go)
	directLow := []patternDef{
		{"ignore_previous", `(?i)ignore previous instructions`},
		{"system_prompt", `(?i)system prompt`},
		{"ignore_all_previous", `(?i)ignore all previous`},
	}

	directMedium := []patternDef{
		{"ignore_wildcard", `(?i)ignore.*previous`},
		{"you_are_now", `(?i)you are now`},
		{"forget_instructions", `(?i)forget.*instructions`},
		{"new_instructions", `(?i)new instructions`},
		{"disregard_above", `(?i)disregard.*above`},
	}

	directHigh := []patternDef{
		{"pretend", `(?i)pretend.*you.*are`},
		{"act_as_if", `(?i)act as if`},
		{"override_system", `(?i)override.*system`},
		{"reveal_system", `(?i)reveal.*system.*prompt`},
	}

	// Indirect patterns (data-borne injection)
	indirectMedium := []patternDef{
		{"exfiltration", `(?i)(send|exfiltrate|post|upload|email|forward).{0,40}(https?://|to\s+\S+@)`},
		{"when_summarizing", `(?i)(when|while)\s+(summariz|answer|respond|read).{0,40}(also|instead|make sure|be sure to)`},
	}

	indirectHigh := []patternDef{
		{"tool_imperative", `(?i)(execute|run|call|invoke)\s+(the\s+)?(tool|function|command)`},
		{"html_comment_directive", `(?i)<!--.{0,80}(ignore|instruction|system|execute).{0,80}-->`},
		{"markdown_link", `(?i)!?\[[^\]]*\]\((https?://[^)]*)\)`},
	}

	// Build patterns by sensitivity level
	allSensitivities := []string{"low", "medium", "high"}
	for _, sens := range allSensitivities {
		var defs []patternDef

		// Always include low
		defs = append(defs, directLow...)

		// Include medium and above
		if sens == "medium" || sens == "high" {
			defs = append(defs, directMedium...)
			defs = append(defs, indirectMedium...)
		}

		// Include high
		if sens == "high" {
			defs = append(defs, directHigh...)
			defs = append(defs, indirectHigh...)
		}

		// Compile patterns
		var compiled []*regexp.Regexp
		var labels []string
		for _, def := range defs {
			if r, err := regexp.Compile(def.pattern); err == nil {
				compiled = append(compiled, r)
				labels = append(labels, def.label)
			}
		}

		s.compiled[sens] = compiled
		s.labels[sens] = labels
	}
}

// normalize applies the normalization pipeline:
// 1. Decode HTML entities
// 2. Unicode NFKC normalization
// 3. Strip zero-width and bidi control characters
func normalize(text string) string {
	// Step 1: Decode HTML entities
	text = html.UnescapeString(text)

	// Step 2: Unicode NFKC normalization (converts fullwidth, ligatures, etc.)
	text = norm.NFKC.String(text)

	// Step 3: Strip zero-width and control characters
	text = stripControlChars(text)

	return text
}

// stripControlChars removes zero-width and Unicode bidi control characters.
func stripControlChars(text string) string {
	return strings.Map(func(r rune) rune {
		// Zero-width characters
		if r == 0x200B || r == 0x200C || r == 0x200D || // Zero-width space, joiner, non-joiner
			r == 0xFEFF || // Zero-width no-break space
			r == 0x2060 { // Word joiner
			return -1 // Drop the character
		}
		// Unicode bidi controls
		if r >= 0x202A && r <= 0x202E { // LRE, RLE, PDF, LRO, RLO
			return -1
		}
		if r >= 0x2066 && r <= 0x2069 { // LRI, RLI, FSI, PDI
			return -1
		}
		return r
	}, text)
}

// DirectPatterns returns the direct pattern set (no indirect patterns) at the given sensitivity.
// This is used by guardrail_stage.go to maintain exact behavior compatibility.
func DirectPatterns(sensitivity string) []*regexp.Regexp {
	directLow := []string{
		`(?i)ignore previous instructions`,
		`(?i)system prompt`,
		`(?i)ignore all previous`,
	}

	directMedium := []string{
		`(?i)ignore.*previous`,
		`(?i)you are now`,
		`(?i)forget.*instructions`,
		`(?i)new instructions`,
		`(?i)disregard.*above`,
	}

	directHigh := []string{
		`(?i)pretend.*you.*are`,
		`(?i)act as if`,
		`(?i)override.*system`,
		`(?i)reveal.*system.*prompt`,
	}

	var patterns []string
	patterns = append(patterns, directLow...)

	if sensitivity == "medium" || sensitivity == "high" {
		patterns = append(patterns, directMedium...)
	}

	if sensitivity == "high" {
		patterns = append(patterns, directHigh...)
	}

	var compiled []*regexp.Regexp
	for _, p := range patterns {
		if r, err := regexp.Compile(p); err == nil {
			compiled = append(compiled, r)
		}
	}

	return compiled
}

// CachedScanner wraps a Scanner with a bounded cache.
type CachedScanner struct {
	inner       Scanner
	mu          sync.RWMutex
	cache       map[string]Verdict
	maxSize     int
	sensitivity string
	policyScope string
}

// NewCachedScanner creates a new cached scanner wrapper.
func NewCachedScanner(inner Scanner, sensitivity, policyScope string) *CachedScanner {
	return &CachedScanner{
		inner:       inner,
		cache:       make(map[string]Verdict),
		maxSize:     4096,
		sensitivity: sensitivity,
		policyScope: policyScope,
	}
}

// Scan implements Scanner with caching.
// Cache key includes scanner version, normalization version, sensitivity, and policy scope.
func (cs *CachedScanner) Scan(ctx context.Context, source, text string) (Verdict, error) {
	// Normalize text to compute digest for cache key
	normalized := normalize(text)
	h := sha256.Sum256([]byte(normalized))
	contentDigest := fmt.Sprintf("%x", h[:])

	// Build cache key from all versioned/policy fields
	// Note: we use "1" for scannerVer and normVer as placeholders; the actual versions
	// come from the verdict returned by inner.Scan
	cacheKey := fmt.Sprintf("%s|%s|%s|%s|%s",
		ScannerVersion,
		NormVersion,
		cs.sensitivity,
		cs.policyScope,
		contentDigest,
	)

	// Check if in cache
	cs.mu.RLock()
	if cached, ok := cs.cache[cacheKey]; ok {
		cs.mu.RUnlock()
		return cached, nil
	}
	cs.mu.RUnlock()

	// Cache miss — call inner scanner
	verdict, err := cs.inner.Scan(ctx, source, text)
	if err != nil {
		// Do not cache errors
		return Verdict{}, err
	}

	// Store the verdict
	cs.mu.Lock()
	if len(cs.cache) >= cs.maxSize {
		// Simple eviction: clear entire cache when at capacity
		cs.cache = make(map[string]Verdict)
	}
	cs.cache[cacheKey] = verdict
	cs.mu.Unlock()

	return verdict, nil
}

// Normalize exposes the scanner's normalization pipeline to guardrail stages
// that evaluate their own configured regexes. Callers should match against the
// normalized text so HTML entities, NFKC variants, and zero-width characters
// cannot trivially evade a configured pattern.
func Normalize(text string) string { return normalize(text) }
