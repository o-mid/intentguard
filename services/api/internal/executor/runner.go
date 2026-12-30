package executor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/ethereum/go-ethereum/common"
	"github.com/ethereum/go-ethereum/core/types"
	planschema "github.com/o-mid/intentguard/packages/plan-schema"
	"github.com/o-mid/intentguard/services/api/internal/policy"
	"github.com/o-mid/intentguard/services/api/internal/store"
)

const (
	StepPending    = "pending"
	StepApproved   = "approved"
	StepSubmitting = "submitting"
	StepSucceeded  = "succeeded"
	StepFailed     = "failed"
)

var (
	ErrPlanNotReady     = errors.New("plan not awaiting approval")
	ErrStepOrder        = errors.New("prior steps incomplete")
	ErrBadStep          = errors.New("step not found")
	ErrApprovalRequired = errors.New("approval payload hash required")
	ErrPayloadChanged   = errors.New("payload changed after approval")
	ErrPolicyRejected   = errors.New("policy rejected stored payload")
	ErrSchemaRejected   = errors.New("schema rejected stored payload")
)

type stepStore interface {
	ByIDForUser(ctx context.Context, planID, userID string) (store.Plan, error)
	RecordApproval(ctx context.Context, planID string, index int, payloadHash string) error
	ClaimStep(ctx context.Context, planID string, index int) (store.PlanStep, error)
	RecordBroadcast(ctx context.Context, planID string, index int, txHash string) error
	FinishStep(ctx context.Context, planID string, index int, status string, txHash, errMsg *string) (store.PlanStep, error)
}

type chainClient interface {
	Send(ctx context.Context, call Call) (common.Hash, error)
	WaitReceipt(ctx context.Context, hash common.Hash) (*types.Receipt, error)
}

type Runner struct {
	Plans       stepStore
	Chain       chainClient
	Deployments Deployments
	Policy      policy.Config
}

type ExecResult struct {
	Step   store.PlanStep
	TxHash string
}

func (r Runner) ApproveStep(ctx context.Context, userID, planID string, index int, payloadHash string) (ExecResult, error) {
	plan, err := r.Plans.ByIDForUser(ctx, planID, userID)
	if err != nil {
		return ExecResult{}, err
	}
	if index < 0 || index >= len(plan.Steps) {
		return ExecResult{}, ErrBadStep
	}
	if plan.Status != "awaiting_approval" && plan.Status != "executing" && plan.Status != "completed" {
		return ExecResult{}, ErrPlanNotReady
	}
	for i := 0; i < index; i++ {
		if plan.Steps[i].Status != StepSucceeded {
			return ExecResult{}, ErrStepOrder
		}
	}

	step := plan.Steps[index]
	if step.Status == StepSucceeded {
		hash := ""
		if step.TxHash != nil {
			hash = *step.TxHash
		}
		return ExecResult{Step: step, TxHash: hash}, nil
	}
	if plan.Status == "completed" {
		return ExecResult{}, ErrPlanNotReady
	}

	if payloadHash == "" {
		return ExecResult{}, ErrApprovalRequired
	}
	currentHash := PayloadHash(step.PayloadJSON)
	if payloadHash != currentHash {
		return ExecResult{}, ErrPayloadChanged
	}
	if step.PayloadHash != "" && step.PayloadHash != currentHash {
		return ExecResult{}, ErrPayloadChanged
	}

	if err := revalidatePlan(plan, r.policy()); err != nil {
		return ExecResult{}, err
	}

	var payload planschema.Step
	if err := json.Unmarshal(step.PayloadJSON, &payload); err != nil {
		return ExecResult{}, err
	}
	call, err := EncodeStep(payload, r.Deployments)
	if err != nil {
		return ExecResult{}, err
	}

	if err := r.Plans.RecordApproval(ctx, planID, index, currentHash); err != nil {
		return ExecResult{}, err
	}

	claimed, err := r.Plans.ClaimStep(ctx, planID, index)
	if err != nil {
		plan, _ = r.Plans.ByIDForUser(ctx, planID, userID)
		if index < len(plan.Steps) && plan.Steps[index].Status == StepSucceeded {
			st := plan.Steps[index]
			hash := ""
			if st.TxHash != nil {
				hash = *st.TxHash
			}
			return ExecResult{Step: st, TxHash: hash}, nil
		}
		return ExecResult{}, err
	}

	if PayloadHash(claimed.PayloadJSON) != currentHash {
		msg := ErrPayloadChanged.Error()
		st, _ := r.Plans.FinishStep(ctx, planID, index, StepFailed, claimed.TxHash, &msg)
		return ExecResult{Step: st}, ErrPayloadChanged
	}

	var txHash common.Hash
	if claimed.TxHash != nil && *claimed.TxHash != "" {
		txHash = common.HexToHash(*claimed.TxHash)
	} else {
		txHash, err = r.Chain.Send(ctx, call)
		if err != nil {
			msg := err.Error()
			st, _ := r.Plans.FinishStep(ctx, planID, index, StepFailed, nil, &msg)
			return ExecResult{Step: st}, err
		}
		if err := r.Plans.RecordBroadcast(ctx, planID, index, txHash.Hex()); err != nil {
			return ExecResult{}, err
		}
	}

	receipt, err := r.Chain.WaitReceipt(ctx, txHash)
	hash := txHash.Hex()
	if err != nil {
		msg := err.Error()
		st, _ := r.Plans.FinishStep(ctx, planID, index, StepFailed, &hash, &msg)
		return ExecResult{Step: st, TxHash: hash}, err
	}
	if receipt.Status != 1 {
		msg := "transaction reverted"
		st, _ := r.Plans.FinishStep(ctx, planID, index, StepFailed, &hash, &msg)
		return ExecResult{Step: st, TxHash: hash}, fmt.Errorf("%s", msg)
	}
	st, err := r.Plans.FinishStep(ctx, planID, index, StepSucceeded, &hash, nil)
	if err != nil {
		return ExecResult{}, err
	}
	return ExecResult{Step: st, TxHash: hash}, nil
}

func (r Runner) policy() policy.Config {
	if r.Policy.MaxSteps == 0 && r.Policy.MaxAmount == nil && len(r.Policy.AllowedTokens) == 0 {
		return policy.DefaultConfig()
	}
	return r.Policy
}

func revalidatePlan(plan store.Plan, cfg policy.Config) error {
	steps := make([]planschema.Step, 0, len(plan.Steps))
	for _, st := range plan.Steps {
		var payload planschema.Step
		if err := json.Unmarshal(st.PayloadJSON, &payload); err != nil {
			return ErrSchemaRejected
		}
		steps = append(steps, payload)
	}
	reconstructed := planschema.Plan{
		SchemaVersion: plan.SchemaVersion,
		Summary:       plan.Summary,
		Steps:         steps,
	}
	if reconstructed.SchemaVersion == "" {
		reconstructed.SchemaVersion = "1"
	}
	if reconstructed.Summary == "" {
		reconstructed.Summary = "stored plan"
	}
	if err := planschema.ValidatePlan(reconstructed); err != nil {
		return fmt.Errorf("%w: %v", ErrSchemaRejected, err)
	}
	if vs := policy.Check(reconstructed, cfg); len(vs) > 0 {
		return fmt.Errorf("%w: %s", ErrPolicyRejected, vs[0].Error())
	}
	return nil
}
