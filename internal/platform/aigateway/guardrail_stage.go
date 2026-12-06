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
	"github.com/redhat/chatplatform/internal/guardrail/injection"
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

// GuardrailStage is a preflight policy stage that evaluates workspace guardrail
// rules against request content. A workspace's guardrails apply to every request
// in that workspace regardless of the requesting principal — they are workspace
// policy, not a per-principal permission.
type GuardrailStage struct {
	reader GuardrailReader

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
func NewGuardrailStage(reader GuardrailReader) *GuardrailStage {
	return &GuardrailStage{
		reader: reader,
		cache:  make(map[uuid.UUID]*cachedGuardrails),
	}
}

func (s *GuardrailStage) Name() string { return "guardrail" }

// EvaluateChat runs the same rule set for the native chat path, which does not
// use the gateway policy pipeline. texts must include all model-bound content
// (user, history, system, RAG context, attachment text).
func (s *GuardrailStage) EvaluateChat(ctx context.Context, workspaceID uuid.UUID, texts []string, maxTokens *int) error {
	return s.Evaluate(ctx, &policy.Request{
		WorkspaceID:  &workspaceID,
		UserMessages: texts,
		MaxTokens:    maxTokens,
	})
}

// Evaluate checks workspace guardrail rules against request content.
func (s *GuardrailStage) Evaluate(ctx context.Context, req *policy.Request) error {
	if req.WorkspaceID == nil {
		return nil // Non-workspace requests have no guardrails
	}

	rules, err := s.getCachedRules(ctx, *req.WorkspaceID)
	if err != nil {
		// Fail closed: a guardrail is a security control, so if we cannot
		// determine the workspace's rules we must not silently let content
		// through. This matches the budget stage, which also blocks on store
		// errors. The 30s cache absorbs transient blips.
		slog.Error("failed to load guardrails — blocking request", "workspace_id", req.WorkspaceID, "error", err)
		return fmt.Errorf("guardrail evaluation unavailable: %w", err)
	}

	if len(rules) == 0 {
		return nil
	}

	for _, cr := range rules {
		// Evaluate rule against content. Guardrails are workspace-wide policy
		// and apply to every request in the workspace regardless of principal.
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
		return s.evaluateTokenLimit(cr, req.UserMessages, req.MaxTokens)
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

func (s *GuardrailStage) evaluateTokenLimit(cr *compiledRule, messages []string, maxTokens *int) (bool, string) {
	var config struct {
		MaxInputTokens  *int     `json:"max_input_tokens"`
		MaxOutputTokens *int     `json:"max_output_tokens"`
		MaxCostUSD      *float64 `json:"max_cost_usd"`
	}
	if err := json.Unmarshal(cr.rule.Config, &config); err != nil {
		return false, ""
	}

	// Estimate input tokens at the conventional ~4 characters/token. This is a
	// safety bound, not a billing calculation: it prevents a configured input
	// cap from being silently ignored when the client omits max_tokens.
	if config.MaxInputTokens != nil && *config.MaxInputTokens > 0 {
		chars := 0
		for _, m := range messages {
			chars += len(m)
		}
		estimated := chars / 4
		if estimated > *config.MaxInputTokens {
			return true, fmt.Sprintf("estimated input tokens %d exceeds limit %d", estimated, *config.MaxInputTokens)
		}
	}

	if config.MaxOutputTokens != nil {
		if maxTokens == nil {
			return true, "max_tokens is required by the workspace output-token limit"
		}
		if *maxTokens > *config.MaxOutputTokens {
			return true, fmt.Sprintf("max_tokens %d exceeds limit %d", *maxTokens, *config.MaxOutputTokens)
		}
	}
	return false, ""
}

func (s *GuardrailStage) evaluateInjectionDetection(cr *compiledRule, messages []string) (bool, string) {
	for _, msg := range messages {
		normalized := injection.Normalize(msg)
		for _, pattern := range cr.patterns {
			if pattern.MatchString(normalized) {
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
					cr.patterns = append(cr.patterns, injection.DirectPatterns(sensConfig.Sensitivity)...)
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
