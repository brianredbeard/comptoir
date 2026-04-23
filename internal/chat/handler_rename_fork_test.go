package chat

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/redhat/chatplatform/internal/auth"
	"github.com/redhat/chatplatform/pkg/models"
	"github.com/stretchr/testify/assert"
)

func TestHandleRenameConversation_NoAuth(t *testing.T) {
	handler := NewHandler(nil, nil, nil, nil /* model lister not needed for these tests */)

	req := httptest.NewRequest("PATCH", "/conversations/"+uuid.New().String()+"/title", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()
	handler.HandleRenameConversation(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleRenameConversation_InvalidID(t *testing.T) {
	handler := NewHandler(nil, nil, newMockChecker(), nil)

	req := httptest.NewRequest("PATCH", "/conversations/not-a-uuid/title", bytes.NewReader([]byte("{}")))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "not-a-uuid")
	req = req.WithContext(context.WithValue(auth.WithUser(context.Background(), &models.User{
		ID: uuid.New(),
	}), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleRenameConversation(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}

func TestHandleForkConversation_NoAuth(t *testing.T) {
	handler := NewHandler(nil, nil, newMockChecker(), nil)

	req := httptest.NewRequest("POST", "/conversations/"+uuid.New().String()+"/fork", bytes.NewReader([]byte("{}")))
	w := httptest.NewRecorder()
	handler.HandleForkConversation(w, req)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
}

func TestHandleForkConversation_InvalidID(t *testing.T) {
	handler := NewHandler(nil, nil, newMockChecker(), nil)

	req := httptest.NewRequest("POST", "/conversations/bad/fork", bytes.NewReader([]byte("{}")))
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", "bad")
	req = req.WithContext(context.WithValue(auth.WithUser(context.Background(), &models.User{
		ID: uuid.New(),
	}), chi.RouteCtxKey, rctx))

	w := httptest.NewRecorder()
	handler.HandleForkConversation(w, req)

	assert.Equal(t, http.StatusBadRequest, w.Code)
}
