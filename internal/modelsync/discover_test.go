package modelsync

import (
	"testing"
)

func TestParseModelsResponse(t *testing.T) {
	body := []byte(`{"object":"list","data":[
		{"id":"meta/llama-3.1-8b-instruct","object":"model","owned_by":"nvidia"},
		{"id":"meta/llama-3.1-8b-instruct","object":"model","owned_by":"nvidia"},
		{"id":"google/gemma-2","owned_by":"google"}
	]}`)
	models, err := ParseModelsResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("len=%d want 2", len(models))
	}
	if models[0].ModelID != "meta/llama-3.1-8b-instruct" {
		t.Fatalf("first=%s", models[0].ModelID)
	}
	if models[0].OwnedBy != "nvidia" {
		t.Fatalf("owned_by=%s", models[0].OwnedBy)
	}
}

func TestParseModelsResponseArray(t *testing.T) {
	body := []byte(`[{"id":"a"},{"id":"b"}]`)
	models, err := ParseModelsResponse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 {
		t.Fatalf("len=%d", len(models))
	}
}
