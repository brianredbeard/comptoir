package openaicompat

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	oaiproto "github.com/redhat/chatplatform/pkg/aigateway/protocol/openai"
	"github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// ============================================================================
// Phase 8B Task 9: X-Gateway-* header HTTP integration matrix.
//
// Drives the real handlers (HandleChatCompletions / HandleResponses) over a
// mock-backed runtime and asserts exact header values on the wire. Covers the
// 12 success cases (2 endpoints x 2 modes x 3 outcomes) plus 6 edge cases.
// ============================================================================

var baselineGatewayHeaders = []string{
	"X-Gateway-Version",
	"X-Gateway-Provider",
	"X-Gateway-Deployment",
	"X-Gateway-Model",
	"X-Gateway-Retry-Count",
}

var conditionalGatewayHeaders = []string{"X-Gateway-Fallback", "X-Gateway-Degraded"}

func allGatewayHeaders() []string {
	return append(append([]string{}, baselineGatewayHeaders...), conditionalGatewayHeaders...)
}

// --- executors ---------------------------------------------------------------

func headerChatExecutor() *mockExecutor {
	return &mockExecutor{completion: &providers.ChatCompletion{
		ID:      "cmpl-1",
		Object:  "chat.completion",
		Model:   "resolved-model",
		Choices: []providers.Choice{{Message: providers.Message{Role: "assistant", Content: "hi"}}},
		Usage:   &providers.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2},
	}}
}

func headerStreamExecutor() *mockExecutor {
	return &mockExecutor{chunks: []providers.ChatCompletionChunk{
		{ID: "c1", Object: "chat.completion.chunk", Model: "resolved-model",
			Choices: []providers.ChunkChoice{{Index: 0, Delta: providers.ChunkDelta{Role: "assistant", Content: "hi"}}}},
		{ID: "c1", Object: "chat.completion.chunk", Model: "resolved-model",
			Choices: []providers.ChunkChoice{{Index: 0, Delta: providers.ChunkDelta{}, FinishReason: "stop"}},
			Usage:   &providers.Usage{PromptTokens: 1, CompletionTokens: 1, TotalTokens: 2}},
	}}
}

func headerRetryableErr() error {
	return &runtime.ProviderError{StatusCode: 503, Err: errors.New("upstream unavailable")}
}

// okDecision builds a succeeding decision for the given mode.
func okDecision(stream bool, provider, deployment string, degraded bool) runtime.RouteDecision {
	var exec runtime.Executor
	if stream {
		exec = headerStreamExecutor()
	} else {
		exec = headerChatExecutor()
	}
	return runtime.RouteDecision{
		Executor:      exec,
		ResolvedModel: "resolved-model",
		ProviderName:  provider,
		DeploymentID:  deployment,
		Degraded:      degraded,
	}
}

// failDecision builds a retryable-failing decision for the given mode (so the
// decisions loop advances to the fallback).
func failDecision(stream bool, provider, deployment string) runtime.RouteDecision {
	var exec runtime.Executor
	if stream {
		exec = &mockExecutor{streamErr: headerRetryableErr()}
	} else {
		exec = &mockExecutor{compErr: headerRetryableErr()}
	}
	return runtime.RouteDecision{
		Executor:      exec,
		ResolvedModel: "resolved-model",
		ProviderName:  provider,
		DeploymentID:  deployment,
	}
}

// matrixRuntime builds a runtime that produces the requested outcome.
func matrixRuntime(stream bool, outcome string) *runtime.Runtime {
	switch outcome {
	case "normal":
		primary := okDecision(stream, "openai", "dep-primary", false)
		return runtime.New(runtime.WithRouter(&mockRouter{decision: &primary}))
	case "fallback":
		primary := failDecision(stream, "primary-prov", "dep-primary")
		fb := okDecision(stream, "fallback-prov", "dep-fallback", false)
		return runtime.New(runtime.WithRouter(&mockRouter{decision: &primary, fallbacks: []runtime.RouteDecision{fb}}))
	case "fallbackDegraded":
		primary := failDecision(stream, "primary-prov", "dep-primary")
		fb := okDecision(stream, "fallback-prov", "dep-fallback", true)
		return runtime.New(runtime.WithRouter(&mockRouter{decision: &primary, fallbacks: []runtime.RouteDecision{fb}}))
	default:
		panic("unknown outcome " + outcome)
	}
}

// --- capturing writer --------------------------------------------------------

// captureRecorder records the header set present at the moment of the first
// write, so streaming tests can prove gateway headers are exposed before the
// first SSE byte. It embeds *httptest.ResponseRecorder (which implements
// http.Flusher) so the streaming path is supported.
type captureRecorder struct {
	*httptest.ResponseRecorder
	mu             sync.Mutex
	sawWrite       bool
	headersAtFirst http.Header
}

func newCaptureRecorder() *captureRecorder {
	return &captureRecorder{ResponseRecorder: httptest.NewRecorder()}
}

func (c *captureRecorder) snapshot() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.sawWrite {
		c.headersAtFirst = c.Header().Clone()
		c.sawWrite = true
	}
}

func (c *captureRecorder) Write(b []byte) (int, error) {
	c.snapshot()
	return c.ResponseRecorder.Write(b)
}

func (c *captureRecorder) WriteHeader(code int) {
	c.snapshot()
	c.ResponseRecorder.WriteHeader(code)
}

func (c *captureRecorder) firstWriteHeaders() http.Header {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.headersAtFirst
}

// noFlusherWriter implements http.ResponseWriter but deliberately NOT
// http.Flusher (recorder is a field, not embedded).
type noFlusherWriter struct {
	rec *httptest.ResponseRecorder
}

func (w *noFlusherWriter) Header() http.Header         { return w.rec.Header() }
func (w *noFlusherWriter) Write(b []byte) (int, error) { return w.rec.Write(b) }
func (w *noFlusherWriter) WriteHeader(code int)        { w.rec.WriteHeader(code) }

// trackingRouter records whether Route was invoked.
type trackingRouter struct{ called *int32 }

func (r *trackingRouter) Route(_ context.Context, _ *core.RouteRequest) (*runtime.RoutePlan, error) {
	atomic.AddInt32(r.called, 1)
	return nil, errors.New("router should not be reached")
}

// countingRecorder counts telemetry calls.
type countingRecorder struct {
	annotate   atomic.Int32
	completion atomic.Int32
}

func (c *countingRecorder) AnnotateRouting(_ context.Context, _ *core.RouteOutcome) {
	c.annotate.Add(1)
}
func (c *countingRecorder) RecordCompletion(_ context.Context, _ *core.RouteOutcome) {
	c.completion.Add(1)
}

// --- request drivers ---------------------------------------------------------

func chatRequest(stream bool) *http.Request {
	body := `{"model":"test/model","messages":[{"role":"user","content":"hi"}]`
	if stream {
		body += `,"stream":true,"stream_options":{"include_usage":true}`
	}
	body += `}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/chat/completions", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return withUserAndPrincipal(req)
}

func responsesRequest(stream bool) *http.Request {
	body := `{"model":"test/model","input":"hi"`
	if stream {
		body += `,"stream":true`
	}
	body += `}`
	req := httptest.NewRequest(http.MethodPost, "/openai/v1/responses", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	return withUserAndPrincipal(req)
}

func dispatch(h *Handler, endpoint string, stream bool, w http.ResponseWriter) {
	if endpoint == "chat" {
		h.HandleChatCompletions(w, chatRequest(stream))
	} else {
		h.HandleResponses(w, responsesRequest(stream))
	}
}

// --- assertions --------------------------------------------------------------

func assertHeaderEquals(t *testing.T, h http.Header, name, want string) {
	t.Helper()
	if got := h.Get(name); got != want {
		t.Errorf("%s: got %q, want %q", name, got, want)
	}
}

func assertHeaderAbsent(t *testing.T, h http.Header, name string) {
	t.Helper()
	if got := h.Get(name); got != "" {
		t.Errorf("%s: expected absent, got %q", name, got)
	}
}

func assertNoGatewayHeaders(t *testing.T, h http.Header) {
	t.Helper()
	for _, name := range allGatewayHeaders() {
		assertHeaderAbsent(t, h, name)
	}
}

// --- the 12 success cases ----------------------------------------------------

func TestGatewayHeaders_SuccessMatrix(t *testing.T) {
	type outcomeSpec struct {
		name           string
		wantProvider   string
		wantDeployment string
		wantRetry      string
		wantFallback   bool
		wantDegraded   bool
	}
	outcomes := []outcomeSpec{
		{"normal", "openai", "dep-primary", "0", false, false},
		{"fallback", "fallback-prov", "dep-fallback", "1", true, false},
		{"fallbackDegraded", "fallback-prov", "dep-fallback", "1", true, true},
	}
	endpoints := []string{"chat", "responses"}
	modes := []struct {
		name   string
		stream bool
	}{{"sync", false}, {"streaming", true}}

	for _, ep := range endpoints {
		for _, m := range modes {
			for _, oc := range outcomes {
				name := fmt.Sprintf("%s/%s/%s", ep, m.name, oc.name)
				t.Run(name, func(t *testing.T) {
					rt := matrixRuntime(m.stream, oc.name)
					h := NewHandler(rt, WithGatewayHeaders(true))
					rec := newCaptureRecorder()

					dispatch(h, ep, m.stream, rec)

					if rec.Code != http.StatusOK {
						t.Fatalf("status: got %d, want 200; body=%s", rec.Code, rec.Body.String())
					}

					hdr := rec.Header()
					assertHeaderEquals(t, hdr, "X-Gateway-Version", "1")
					assertHeaderEquals(t, hdr, "X-Gateway-Provider", oc.wantProvider)
					assertHeaderEquals(t, hdr, "X-Gateway-Deployment", oc.wantDeployment)
					assertHeaderEquals(t, hdr, "X-Gateway-Model", "resolved-model")
					assertHeaderEquals(t, hdr, "X-Gateway-Retry-Count", oc.wantRetry)

					if oc.wantFallback {
						assertHeaderEquals(t, hdr, "X-Gateway-Fallback", "true")
					} else {
						assertHeaderAbsent(t, hdr, "X-Gateway-Fallback")
					}
					if oc.wantDegraded {
						assertHeaderEquals(t, hdr, "X-Gateway-Degraded", "true")
					} else {
						assertHeaderAbsent(t, hdr, "X-Gateway-Degraded")
					}

					// Streaming: the baseline headers must be visible at the
					// moment of the first SSE write, not merely at the end.
					if m.stream {
						first := rec.firstWriteHeaders()
						if first == nil {
							t.Fatal("no write was captured for streaming response")
						}
						for _, hn := range baselineGatewayHeaders {
							if first.Get(hn) == "" {
								t.Errorf("%s missing at first SSE write", hn)
							}
						}
					}
				})
			}
		}
	}
}

// --- the 6 edge cases --------------------------------------------------------

// Edge 1: all deployments fail -> error response, zero gateway headers.
func TestGatewayHeaders_AllDeploymentsFail_NoHeaders(t *testing.T) {
	// Generic (non-retryable) error on the only deployment -> runtime returns error.
	primary := runtime.RouteDecision{
		Executor:      &mockExecutor{compErr: errors.New("boom")},
		ResolvedModel: "resolved-model", ProviderName: "p1", DeploymentID: "d1",
	}
	rt := runtime.New(runtime.WithRouter(&mockRouter{decision: &primary}))
	h := NewHandler(rt, WithGatewayHeaders(true))
	rec := httptest.NewRecorder()

	h.HandleChatCompletions(rec, chatRequest(false))

	if rec.Code == http.StatusOK {
		t.Fatalf("expected error status, got 200")
	}
	assertNoGatewayHeaders(t, rec.Header())
}

// Edge 2: all candidates filtered -> zero headers, telemetry still emitted.
func TestGatewayHeaders_AllFilteredOut_NoHeadersButTelemetry(t *testing.T) {
	filtered := &runtime.FilteredRouteError{
		Err: errors.New("all candidates filtered"),
		FilteredCandidates: []core.FilteredCandidate{
			{DeploymentID: "d1", ProviderName: "p1", ModelID: "m1", FilterName: "health", Reason: "unhealthy"},
		},
	}
	rec := &countingRecorder{}
	rt := runtime.New(runtime.WithRouter(&mockRouter{err: filtered}), runtime.WithTelemetryRecorder(rec))
	h := NewHandler(rt, WithGatewayHeaders(true))
	w := httptest.NewRecorder()

	h.HandleChatCompletions(w, chatRequest(false))

	if w.Code == http.StatusOK {
		t.Fatalf("expected error status, got 200")
	}
	assertNoGatewayHeaders(t, w.Header())
	if got := rec.completion.Load(); got != 1 {
		t.Errorf("RecordCompletion on all-filtered-out: got %d, want 1", got)
	}
}

// Edge 3: streaming writer lacks http.Flusher -> HTTP 500 and runtime not
// invoked. Both endpoints have independent Flusher pre-checks, so both are tested.
func TestGatewayHeaders_StreamingNoFlusher_500AndRuntimeNotInvoked(t *testing.T) {
	for _, ep := range []string{"chat", "responses"} {
		t.Run(ep, func(t *testing.T) {
			var called int32
			rt := runtime.New(runtime.WithRouter(&trackingRouter{called: &called}))
			h := NewHandler(rt, WithGatewayHeaders(true))
			w := &noFlusherWriter{rec: httptest.NewRecorder()}

			if ep == "chat" {
				h.HandleChatCompletions(w, chatRequest(true))
			} else {
				h.HandleResponses(w, responsesRequest(true))
			}

			if w.rec.Code != http.StatusInternalServerError {
				t.Fatalf("status: got %d, want 500", w.rec.Code)
			}
			if atomic.LoadInt32(&called) != 0 {
				t.Errorf("runtime.Route was invoked %d times; expected 0 (Flusher check must precede routing)", called)
			}
			assertNoGatewayHeaders(t, w.rec.Header())
		})
	}
}

// Edge 4: nil RouteOutcome -> zero headers (helper nil-safety contract).
func TestGatewayHeaders_NilOutcome_NoHeaders(t *testing.T) {
	rec := httptest.NewRecorder()
	oaiproto.SetGatewayHeaders(rec, nil, true)
	assertNoGatewayHeaders(t, rec.Header())
}

// Edge 5: header flag disabled -> zero headers on an otherwise-successful call.
func TestGatewayHeaders_FlagDisabled_NoHeaders(t *testing.T) {
	rt := matrixRuntime(false, "normal")
	h := NewHandler(rt) // WithGatewayHeaders not applied -> disabled
	rec := httptest.NewRecorder()

	h.HandleChatCompletions(rec, chatRequest(false))

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	assertNoGatewayHeaders(t, rec.Header())
}

// Edge 6: header flag enabled -> at least the five baseline headers present.
func TestGatewayHeaders_FlagEnabled_BaselinePresent(t *testing.T) {
	rt := matrixRuntime(false, "normal")
	h := NewHandler(rt, WithGatewayHeaders(true))
	rec := httptest.NewRecorder()

	h.HandleChatCompletions(rec, chatRequest(false))

	if rec.Code != http.StatusOK {
		t.Fatalf("status: got %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	for _, name := range baselineGatewayHeaders {
		if rec.Header().Get(name) == "" {
			t.Errorf("%s: expected present when flag enabled", name)
		}
	}
}
