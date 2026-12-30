package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/o-mid/intentguard/services/api/internal/auth"
	"github.com/o-mid/intentguard/services/api/internal/executor"
	"github.com/o-mid/intentguard/services/api/internal/store"
)

type stubExecutor struct {
	lastHash string
	err      error
}

func (s *stubExecutor) ApproveStep(_ context.Context, _, _ string, _ int, payloadHash string) (executor.ExecResult, error) {
	s.lastHash = payloadHash
	if s.err != nil {
		return executor.ExecResult{}, s.err
	}
	return executor.ExecResult{
		Step:   store.PlanStep{Index: 0, Status: "succeeded"},
		TxHash: "0xabc",
	}, nil
}

func TestApproveRequiresPayloadHash(t *testing.T) {
	tokens, err := auth.NewTokenIssuer("test-secret", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := tokens.Issue("user-1")
	if err != nil {
		t.Fatal(err)
	}
	stub := &stubExecutor{err: executor.ErrApprovalRequired}
	mux := NewMux(AuthHandlers{}, IntentHandlers{}, StepHandlers{Executor: stub}, tokens, nil)

	req := httptest.NewRequest(http.MethodPost, "/plans/plan-1/steps/0/approve", bytes.NewBufferString(`{}`))
	req.Header.Set("Authorization", "Bearer "+issued.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
	var body errorBody
	if err := json.NewDecoder(rr.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Error != "approval_required" {
		t.Fatalf("error=%q", body.Error)
	}
}

func TestApproveRejectsChangedPayload(t *testing.T) {
	tokens, err := auth.NewTokenIssuer("test-secret", time.Minute, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	issued, err := tokens.Issue("user-1")
	if err != nil {
		t.Fatal(err)
	}
	stub := &stubExecutor{err: executor.ErrPayloadChanged}
	mux := NewMux(AuthHandlers{}, IntentHandlers{}, StepHandlers{Executor: stub}, tokens, nil)

	req := httptest.NewRequest(http.MethodPost, "/plans/plan-1/steps/0/approve", bytes.NewBufferString(`{"payload_hash":"abc"}`))
	req.Header.Set("Authorization", "Bearer "+issued.AccessToken)
	req.Header.Set("Content-Type", "application/json")
	rr := httptest.NewRecorder()
	mux.ServeHTTP(rr, req)
	if rr.Code != http.StatusConflict {
		t.Fatalf("status=%d body=%s", rr.Code, rr.Body.String())
	}
}
