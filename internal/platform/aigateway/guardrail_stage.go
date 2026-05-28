package aigateway

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/rebac"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	"github.com/redhat/chatplatform/pkg/aigateway/policy"
)

// GuardrailReader abstracts guardrail store access for the stage.
type GuardrailReader interface {
	ListEnabled(ctx context.Context, workspaceID uuid.UUID) ([]*GuardrailRule, error)
}

// GuardrailRule is the stage's view of a guardrail (decoupled from usage.Guardrail to avoid import cycle).
type GuardrailRule struct {
	ID       uuid.UUID
	Name     string
	RuleType string
	Config   json.RawMessage
	Action   string
	Priority int
}

// GuardrailStage is a preflight policy stage that evaluates workspace guardrail rules.
// Checks per-guardrail guardrail#apply permission and evaluates content against rules.
type GuardrailStage struct {
	reader  GuardrailReader
	checker rebac.Checker

	// Cache: workspace_id → compiled rules, 30s TTL
	mu    sync.RWMutex
	cache map[uuid.UUID]*cachedGuardrails
}

type cachedGuardrails struct {
	rules     []*compiledRule
	expiresAt time.Time
}

type compiledRule struct {
	rule     *GuardrailRule
	patterns []*regexp.Regexp // compiled regex patterns (for content_filter and injection_detection)
}

// NewGuardrailStage creates a new guardrail policy stage.
func NewGuardrailStage(reader GuardrailReader, checker rebac.Checker) *GuardrailStage {
	return &GuardrailStage{
		reader:  reader,
		checker: checker,
		cache:   make(map[uuid.UUID]*cachedGuardrails),
	}
}

func (s *GuardrailStage) Name() string { return "guardrail" }

// Evaluate checks workspace guardrail rules against request content.
func (s *GuardrailStage) Evaluate(ctx context.Context, req *policy.Request) error {
	if req.WorkspaceID == nil {
		return nil // Non-workspace requests have no guardrails
	}

	rules, err := s.getCachedRules(ctx, *req.WorkspaceID)
	if err != nil {
		slog.Warn("failed to load guardrails", "workspace_id", req.WorkspaceID, "error", err)
		return nil // Fail-open on load errors (guardrails are advisory, not auth)
	}

	if len(rules) == 0 {
		return nil
	}

	for _, cr := range rules {
		// Per-guardrail guardrail#apply check
		if s.checker != nil {
			allowed, checkErr := s.checker.Check(ctx, rebac.CheckRequest{
				ResourceType: "guardrail",
				ResourceID:   cr.rule.ID.String(),
				Permission:   "apply",
				SubjectType:  string(req.Principal.SubjectType),
				SubjectID:    req.Principal.ID.String(),
			})
			if checkErr != nil {
				slog.Warn("guardrail apply check failed", "guardrail_id", cr.rule.ID, "error", checkErr)
				continue // Skip on check error
			}
			if !allowed {
				continue // This guardrail doesn't apply to this principal
			}
		}

		// Evaluate rule against content
		matched, detail := s.evaluateRule(cr, req)
		if !matched {
			continue
		}

		switch cr.rule.Action {
		case "block":
			return fmt.Errorf("%s: %s: %w", cr.rule.Name, detail, core.ErrGuardrailViolation)
		case "warn":
			slog.Warn("guardrail warning", "guardrail", cr.rule.Name, "detail", detail, "workspace_id", req.WorkspaceID)
		case "log":
			slog.Info("guardrail match", "guardrail", cr.rule.Name, "detail", detail, "workspace_id", req.WorkspaceID)
		}
	}

	return nil
}

// evaluateRule checks a single rule against the request content.
func (s *GuardrailStage) evaluateRule(cr *compiledRule, req *policy.Request) (bool, string) {
	switch cr.rule.RuleType {
	case "content_filter":
		return s.evaluateContentFilter(cr, req.UserMessages)
	case "topic_restriction":
		return s.evaluateTopicRestriction(cr, req.UserMessages)
	case "token_limit":
		return s.evaluateTokenLimit(cr, req.MaxTokens)
	case "injection_detection":
		return s.evaluateInjectionDetection(cr, req.UserMessages)
	default:
		return false, ""
	}
}

func (s *GuardrailStage) evaluateContentFilter(cr *compiledRule, messages []string) (bool, string) {
	for _, msg := range messages {
		for _, pattern := range cr.patterns {
			if pattern.MatchString(msg) {
				return true, fmt.Sprintf("content matched pattern: %s", pattern.String())
			}
		}
	}
	return false, ""
}

func (s *GuardrailStage) evaluateTopicRestriction(cr *compiledRule, messages []string) (bool, string) {
	var config struct {
		AllowedTopics []string `json:"allowed_topics"`
	}
	if err := json.Unmarshal(cr.rule.Config, &config); err != nil {
		return false, ""
	}

	if len(config.AllowedTopics) == 0 {
		return false, ""
	}

	// Check if any user message contains an allowed topic keyword
	for _, msg := range messages {
		msgLower := strings.ToLower(msg)
		topicFound := false
		for _, topic := range config.AllowedTopics {
			if strings.Contains(msgLower, strings.ToLower(topic)) {
				topicFound = true
				break
			}
		}
		if !topicFound {
			return true, fmt.Sprintf("message does not match allowed topics: %v", config.AllowedTopics)
		}
	}
	return false, ""
}

func (s *GuardrailStage) evaluateTokenLimit(cr *compiledRule, maxTokens *int) (bool, string) {
	var config struct {
		MaxInputTokens  *int     `json:"max_input_tokens"`
		MaxOutputTokens *int     `json:"max_output_tokens"`
		MaxCostUSD      *float64 `json:"max_cost_usd"`
	}
	if err := json.Unmarshal(cr.rule.Config, &config); err != nil {
		return false, ""
	}

	if maxTokens != nil && config.MaxOutputTokens != nil {
		if *maxTokens > *config.MaxOutputTokens {
			return true, fmt.Sprintf("max_tokens %d exceeds limit %d", *maxTokens, *config.MaxOutputTokens)
		}
	}
	return false, ""
}

func (s *GuardrailStage) evaluateInjectionDetection(cr *compiledRule, messages []string) (bool, string) {
	for _, msg := range messages {
		for _, pattern := range cr.patterns {
			if pattern.MatchString(msg) {
				return true, "potential prompt injection detected"
			}
		}
	}
	return false, ""
}

// getCachedRules returns compiled guardrail rules for a workspace (30s TTL cache).
func (s *GuardrailStage) getCachedRules(ctx context.Context, workspaceID uuid.UUID) ([]*compiledRule, error) {
	s.mu.RLock()
	if cached, ok := s.cache[workspaceID]; ok && time.Now().Before(cached.expiresAt) {
		s.mu.RUnlock()
		return cached.rules, nil
	}
	s.mu.RUnlock()

	// Cache miss — load from store
	guardrails, err := s.reader.ListEnabled(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	var rules []*compiledRule
	for _, g := range guardrails {
		cr := &compiledRule{rule: g}

		// Compile regex patterns for content_filter and injection_detection
		if g.RuleType == "content_filter" || g.RuleType == "injection_detection" {
			var config struct {
				Patterns []string `json:"patterns"`
			}
			if err := json.Unmarshal(g.Config, &config); err == nil {
				for _, p := range config.Patterns {
					if compiled, err := regexp.Compile(p); err == nil {
						cr.patterns = append(cr.patterns, compiled)
					}
				}
			}

			// For injection_detection, add built-in patterns based on sensitivity
			if g.RuleType == "injection_detection" {
				var sensConfig struct {
					Sensitivity string `json:"sensitivity"`
				}
				if err := json.Unmarshal(g.Config, &sensConfig); err == nil {
					cr.patterns = append(cr.patterns, injectionPatterns(sensConfig.Sensitivity)...)
				}
			}
		}

		rules = append(rules, cr)
	}

	// Cache
	s.mu.Lock()
	s.cache[workspaceID] = &cachedGuardrails{rules: rules, expiresAt: time.Now().Add(30 * time.Second)}
	s.mu.Unlock()

	return rules, nil
}

// injectionPatterns returns compiled regex patterns for prompt injection detection at the given sensitivity.
func injectionPatterns(sensitivity string) []*regexp.Regexp {
	var patterns []string

	// Low: exact match on common injection phrases
	patterns = append(patterns,
		`(?i)ignore previous instructions`,
		`(?i)system prompt`,
		`(?i)ignore all previous`,
	)

	if sensitivity == "medium" || sensitivity == "high" {
		// Medium: partial match patterns
		patterns = append(patterns,
			`(?i)ignore.*previous`,
			`(?i)you are now`,
			`(?i)forget.*instructions`,
			`(?i)new instructions`,
			`(?i)disregard.*above`,
		)
	}

	if sensitivity == "high" {
		// High: broader patterns
		patterns = append(patterns,
			`(?i)pretend.*you.*are`,
			`(?i)act as if`,
			`(?i)override.*system`,
			`(?i)reveal.*system.*prompt`,
		)
	}

	var compiled []*regexp.Regexp
	for _, p := range patterns {
		if r, err := regexp.Compile(p); err == nil {
			compiled = append(compiled, r)
		}
	}
	return compiled
}
