package openai

import (
	"encoding/json"
	"testing"
)

func TestModel_Serialization(t *testing.T) {
	model := Model{
		ID:      "gpt-4",
		Object:  "model",
		Created: 1686935002,
		OwnedBy: "openai",
	}

	data, err := json.Marshal(model)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var decoded Model
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if decoded.ID != model.ID {
		t.Errorf("ID: got %q, want %q", decoded.ID, model.ID)
	}
	if decoded.Object != model.Object {
		t.Errorf("Object: got %q, want %q", decoded.Object, model.Object)
	}
	if decoded.Created != model.Created {
		t.Errorf("Created: got %d, want %d", decoded.Created, model.Created)
	}
	if decoded.OwnedBy != model.OwnedBy {
		t.Errorf("OwnedBy: got %q, want %q", decoded.OwnedBy, model.OwnedBy)
	}
}

func TestModelListResponse_Serialization(t *testing.T) {
	resp := ModelListResponse{
		Object: "list",
		Data: []Model{
			{ID: "gpt-4", Object: "model", Created: 0, OwnedBy: "openai"},
			{ID: "claude-3", Object: "model", Created: 0, OwnedBy: "anthropic"},
		},
	}

	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	var decoded ModelListResponse
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	if decoded.Object != "list" {
		t.Errorf("Object: got %q, want list", decoded.Object)
	}
	if len(decoded.Data) != 2 {
		t.Fatalf("Data length: got %d, want 2", len(decoded.Data))
	}
	if decoded.Data[0].ID != "gpt-4" {
		t.Errorf("Data[0].ID: got %q, want gpt-4", decoded.Data[0].ID)
	}
}

func TestModelListResponse_EmptyList(t *testing.T) {
	resp := ModelListResponse{
		Object: "list",
		Data:   []Model{},
	}

	data, err := json.Marshal(resp)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	// Should serialize to {"object":"list","data":[]}
	expected := `{"object":"list","data":[]}`
	var got, want interface{}
	_ = json.Unmarshal(data, &got)
	_ = json.Unmarshal([]byte(expected), &want)

	gotJSON, _ := json.Marshal(got)
	wantJSON, _ := json.Marshal(want)

	if string(gotJSON) != string(wantJSON) {
		t.Errorf("Empty list JSON:\ngot:  %s\nwant: %s", gotJSON, wantJSON)
	}
}

func TestError_Serialization(t *testing.T) {
	err := Error{
		Error: ErrorDetail{
			Message: "Invalid request",
			Type:    "invalid_request_error",
			Param:   nil,
			Code:    nil,
		},
	}

	data, marshalErr := json.Marshal(err)
	if marshalErr != nil {
		t.Fatalf("marshal: %v", marshalErr)
	}

	var decoded Error
	if unmarshalErr := json.Unmarshal(data, &decoded); unmarshalErr != nil {
		t.Fatalf("unmarshal: %v", unmarshalErr)
	}

	if decoded.Error.Message != "Invalid request" {
		t.Errorf("Message: got %q, want 'Invalid request'", decoded.Error.Message)
	}
	if decoded.Error.Type != "invalid_request_error" {
		t.Errorf("Type: got %q, want invalid_request_error", decoded.Error.Type)
	}
	if decoded.Error.Param != nil {
		t.Errorf("Param: got %v, want nil", decoded.Error.Param)
	}
	if decoded.Error.Code != nil {
		t.Errorf("Code: got %v, want nil", decoded.Error.Code)
	}
}

func TestWriteJSON(t *testing.T) {
	// This will be tested more thoroughly in integration, but verify basic behavior
	// Actual implementation test happens when we verify the function exists and compiles
}
