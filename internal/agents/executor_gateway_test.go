package agents

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/mozilla-ai/any-llm-go/providers"
	"github.com/redhat/chatplatform/pkg/aigateway/core"
	gwruntime "github.com/redhat/chatplatform/pkg/aigateway/runtime"
)

// The gateway adapter must delegate to the runtime and surface errors safely:
// a failed completion returns an error, and the stream path returns a closed
// chunk channel plus the error on the error channel (no nil-channel deadlock).
func TestGatewayProvider_ErrorPathContract(t *testing.T) {
	rt := gwruntime.New() // no router configured -> Execute/ExecuteStream error
	gp := &gatewayProvider{
		rt:        rt,
		principal: core.Principal{ID: uuid.New(), SubjectType: core.SubjectTypeUser},
	}

	if gp.Name() != "aigateway" {
		t.Errorf("Name() = %q, want aigateway", gp.Name())
	}

	if _, err := gp.Completion(context.Background(), providers.CompletionParams{Model: "x"}); err == nil {
		t.Error("expected error from unconfigured runtime")
	}

	chunks, errs := gp.CompletionStream(context.Background(), providers.CompletionParams{Model: "x"})
	if _, ok := <-chunks; ok {
		t.Error("expected chunk channel to be closed on error")
	}
	if err := <-errs; err == nil {
		t.Error("expected error on the error channel")
	}
}
