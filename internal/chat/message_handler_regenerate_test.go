package chat

import (
	"bytes"
	"context"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

func TestHandleRegenerateMessage_NoAuth(t *testing.T) {
	msgHandler := NewMessageHandler(nil, nil, nil, nil, nil, nil)

	convID := uuid.New()
	req := httptest.NewRequest("POST", "/conversations/"+convID.String()+"/messages/regenerate", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()

	msgHandler.HandleRegenerateMessage(w, req)

	assert.Equal(t, 401, w.Code)
}

func TestHandleRegenerateMessage_InvalidID(t *testing.T) {
	msgHandler := NewMessageHandler(nil, nil, nil, nil, nil, nil)

	req := httptest.NewRequest("POST", "/conversations/not-a-uuid/messages/regenerate", bytes.NewReader([]byte("{}")))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "not-a-uuid")
	req = req.WithContext(context.WithValue(auth.WithUser(context.Background(), &models.User{
		ID: uuid.New(),
	}), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	msgHandler.HandleRegenerateMessage(w, req)

	assert.Equal(t, 400, w.Code)
}

func TestHandleRegenerateMessage_RouteRegistered(t *testing.T) {
	msgHandler := NewMessageHandler(nil, nil, nil, nil, nil, nil)
	r := chi.NewRouter()
	msgHandler.RegisterMessageRoutes(r)

	// Verify route is registered
	routes := r.Routes()
	found := false
	for _, route := range routes {
		if route.Pattern == "/conversations/{id}/messages/regenerate" {
			found = true
			break
		}
	}

	assert.True(t, found, "regenerate route should be registered")
}
