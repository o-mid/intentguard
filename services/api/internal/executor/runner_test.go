package executor

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	planschema "github.com/o-mid/intentguard/packages/plan-schema"
	"github.com/o-mid/intentguard/services/api/internal/store"
)

type memSteps struct {
	mu   sync.Mutex
	plan store.Plan
}

func (m *memSteps) ByIDForUser(context.Context, string, string) (store.Plan, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return clonePlan(m.plan), nil
}

func (m *memSteps) RecordApproval(_ context.Context, _ string, index int, payloadHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.plan.Steps[index]
	st.ApprovedPayloadHash = &payloadHash
	if st.Status == StepPending {
		st.Status = StepApproved
	}
	m.plan.Steps[index] = st
	return nil
}

func (m *memSteps) ClaimStep(_ context.Context, _ string, index int) (store.PlanStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.plan.Steps[index]
	if st.Status == StepSucceeded || st.Status == StepSubmitting {
		return store.PlanStep{}, store.ErrConflict
	}
	st.Status = StepSubmitting
	m.plan.Steps[index] = st
	return st, nil
}

func (m *memSteps) RecordBroadcast(_ context.Context, _ string, index int, txHash string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.plan.Steps[index]
	st.TxHash = &txHash
	m.plan.Steps[index] = st
	return nil
}

func (m *memSteps) FinishStep(_ context.Context, _ string, index int, status string, txHash, errMsg *string) (store.PlanStep, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := m.plan.Steps[index]
	st.Status = status
	st.TxHash = txHash
	st.Error = errMsg
	m.plan.Steps[index] = st
	return st, nil
}

func clonePlan(p store.Plan) store.Plan {
	out := p
	out.Steps = append([]store.PlanStep(nil), p.Steps...)
	return out
}

type fakeChain struct {
	sends atomic.Int32
}

func (f *fakeChain) Send(context.Context, Call) (common.Hash, error) {
	f.sends.Add(1)
	return common.HexToHash("0xabc"), nil
}

func (f *fakeChain) WaitReceipt(context.Context, common.Hash) (*types.Receipt, error) {
	return &types.Receipt{Status: 1}, nil
}

func approvePayload(t *testing.T) (json.RawMessage, string) {
	t.Helper()
	payload, err := json.Marshal(planschema.Step{Action: "approve", Token: "MOCK_USDC", Spender: "MockSwapRouter", Amount: "1"})
	if err != nil {
		t.Fatal(err)
	}
	return payload, PayloadHash(payload)
}

func pendingApprovePlan(t *testing.T) store.Plan {
	t.Helper()
	payload, hash := approvePayload(t)
	return store.Plan{
		Status:        "awaiting_approval",
		SchemaVersion: "1",
		Summary:       "Approve 1 MOCK_USDC",
		Steps: []store.PlanStep{{
			Index: 0, Action: "approve", Status: StepPending, PayloadJSON: payload, PayloadHash: hash,
		}},
	}
}

func TestApproveStep_idempotentSucceeded(t *testing.T) {
	hash := "0xabc"
	payload, payloadHash := approvePayload(t)
	r := Runner{
		Plans: &memSteps{plan: store.Plan{
			Status: "awaiting_approval",
			Steps: []store.PlanStep{{
				Index: 0, Action: "approve", Status: StepSucceeded, TxHash: &hash, PayloadJSON: payload, PayloadHash: payloadHash,
			}},
		}},
		Deployments: testDeployments(),
	}
	res, err := r.ApproveStep(context.Background(), "u", "p", 0, payloadHash)
	if err != nil {
		t.Fatal(err)
	}
	if res.TxHash != hash || res.Step.Status != StepSucceeded {
		t.Fatalf("got %+v", res)
	}
}

func TestApproveStep_rejectsMissingApprovalHash(t *testing.T) {
	chain := &fakeChain{}
	r := Runner{
		Plans:       &memSteps{plan: pendingApprovePlan(t)},
		Chain:       chain,
		Deployments: testDeployments(),
	}
	_, err := r.ApproveStep(context.Background(), "u", "p", 0, "")
	if !errors.Is(err, ErrApprovalRequired) {
		t.Fatalf("err=%v", err)
	}
	if chain.sends.Load() != 0 {
		t.Fatalf("sends=%d", chain.sends.Load())
	}
}

func TestApproveStep_rejectsPayloadChangedAfterApproval(t *testing.T) {
	chain := &fakeChain{}
	plan := pendingApprovePlan(t)
	originalHash := plan.Steps[0].PayloadHash
	changed, err := json.Marshal(planschema.Step{Action: "approve", Token: "MOCK_USDC", Spender: "MockSwapRouter", Amount: "9"})
	if err != nil {
		t.Fatal(err)
	}
	plan.Steps[0].PayloadJSON = changed
	r := Runner{
		Plans:       &memSteps{plan: plan},
		Chain:       chain,
		Deployments: testDeployments(),
	}
	_, err = r.ApproveStep(context.Background(), "u", "p", 0, originalHash)
	if !errors.Is(err, ErrPayloadChanged) {
		t.Fatalf("err=%v", err)
	}
	if chain.sends.Load() != 0 {
		t.Fatalf("sends=%d", chain.sends.Load())
	}
}

func TestApproveStep_rejectsUnknownSpenderAtExecute(t *testing.T) {
	chain := &fakeChain{}
	payload, err := json.Marshal(planschema.Step{
		Action: "approve", Token: "MOCK_USDC", Spender: "0xdeaddeaddeaddeaddeaddeaddeaddeaddeaddead", Amount: "1",
	})
	if err != nil {
		t.Fatal(err)
	}
	hash := PayloadHash(payload)
	r := Runner{
		Plans: &memSteps{plan: store.Plan{
			Status:        "awaiting_approval",
			SchemaVersion: "1",
			Summary:       "bad spender",
			Steps: []store.PlanStep{{
				Index: 0, Action: "approve", Status: StepPending, PayloadJSON: payload, PayloadHash: hash,
			}},
		}},
		Chain:       chain,
		Deployments: testDeployments(),
	}
	_, err = r.ApproveStep(context.Background(), "u", "p", 0, hash)
	if !errors.Is(err, ErrPolicyRejected) {
		t.Fatalf("err=%v", err)
	}
	if chain.sends.Load() != 0 {
		t.Fatalf("sends=%d", chain.sends.Load())
	}
}

func TestApproveStep_doubleSubmitSendsOnce(t *testing.T) {
	chain := &fakeChain{}
	plan := pendingApprovePlan(t)
	hash := plan.Steps[0].PayloadHash
	r := Runner{
		Plans:       &memSteps{plan: plan},
		Chain:       chain,
		Deployments: testDeployments(),
	}

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := r.ApproveStep(context.Background(), "u", "p", 0, hash)
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil && !errors.Is(err, store.ErrConflict) {
			t.Fatalf("err=%v", err)
		}
	}
	if chain.sends.Load() != 1 {
		t.Fatalf("sends=%d want 1", chain.sends.Load())
	}

	res, err := r.ApproveStep(context.Background(), "u", "p", 0, hash)
	if err != nil {
		t.Fatal(err)
	}
	if res.Step.Status != StepSucceeded {
		t.Fatalf("status=%s", res.Step.Status)
	}
	if chain.sends.Load() != 1 {
		t.Fatalf("replay sends=%d", chain.sends.Load())
	}
}

func TestApproveStep_replayCompletedPlanDoesNotResend(t *testing.T) {
	chain := &fakeChain{}
	payload, hash := approvePayload(t)
	tx := "0xabc"
	r := Runner{
		Plans: &memSteps{plan: store.Plan{
			Status: "completed",
			Steps: []store.PlanStep{{
				Index: 0, Action: "approve", Status: StepSucceeded, TxHash: &tx, PayloadJSON: payload, PayloadHash: hash,
			}},
		}},
		Chain:       chain,
		Deployments: testDeployments(),
	}
	res, err := r.ApproveStep(context.Background(), "u", "p", 0, hash)
	if err != nil {
		t.Fatal(err)
	}
	if res.TxHash != tx {
		t.Fatalf("tx=%s", res.TxHash)
	}
	if chain.sends.Load() != 0 {
		t.Fatalf("sends=%d", chain.sends.Load())
	}
}

func TestApproveStep_retryUsesBroadcastHash(t *testing.T) {
	chain := &fakeChain{}
	plan := pendingApprovePlan(t)
	hash := plan.Steps[0].PayloadHash
	tx := "0xabc"
	plan.Steps[0].Status = StepFailed
	plan.Steps[0].TxHash = &tx
	r := Runner{
		Plans:       &memSteps{plan: plan},
		Chain:       chain,
		Deployments: testDeployments(),
	}
	res, err := r.ApproveStep(context.Background(), "u", "p", 0, hash)
	if err != nil {
		t.Fatal(err)
	}
	if common.HexToHash(res.TxHash) != common.HexToHash(tx) {
		t.Fatalf("tx=%s", res.TxHash)
	}
	if chain.sends.Load() != 0 {
		t.Fatalf("sends=%d want 0", chain.sends.Load())
	}
}
