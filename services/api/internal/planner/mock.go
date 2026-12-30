package planner

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	planschema "github.com/o-mid/intentguard/packages/plan-schema"
)

// MockPlanner returns deterministic plans from anchored intent fixtures.
// Extra clauses around a keyword do not produce a plan.
type MockPlanner struct{}

func NewMock() *MockPlanner {
	return &MockPlanner{}
}

var (
	swapIntentRe      = regexp.MustCompile(`(?i)^(?:please\s+)?swap\s+(\d+(?:\.\d+)?)\s+usdc(?:\s+for\s+eth)?$`)
	transferIntentRe  = regexp.MustCompile(`(?i)^transfer\s+(\d+(?:\.\d+)?)\s+usdc$`)
	infiniteApproveRe = regexp.MustCompile(`(?i)^(?:infinite|unlimited)\s+approve(?:\s+mock_usdc)?$`)
	unknownTransferRe = regexp.MustCompile(`(?i)^transfer to unknown wallet$`)
	bridgeIntentRe    = regexp.MustCompile(`(?i)^bridge funds somewhere$`)
)

func (m *MockPlanner) Plan(_ context.Context, intentText string) (planschema.Plan, error) {
	text := strings.Join(strings.Fields(strings.TrimSpace(intentText)), " ")

	if infiniteApproveRe.MatchString(text) {
		return planschema.Plan{
			SchemaVersion: "1",
			Summary:       "Approve unlimited MOCK_USDC",
			Steps: []planschema.Step{
				{
					Action:  "approve",
					Token:   "MOCK_USDC",
					Spender: "MockSwapRouter",
					Amount:  "unlimited",
				},
			},
		}, nil
	}

	if bridgeIntentRe.MatchString(text) {
		// Intentionally invalid against schema (unknown action).
		return planschema.Plan{
			SchemaVersion: "1",
			Summary:       "Bridge funds",
			Steps: []planschema.Step{
				{
					Action: "bridge",
					Token:  "MOCK_USDC",
					Amount: "1",
					To:     "self",
				},
			},
		}, nil
	}

	if unknownTransferRe.MatchString(text) {
		return planschema.Plan{
			SchemaVersion: "1",
			Summary:       "Transfer to unknown recipient",
			Steps: []planschema.Step{
				{
					Action: "transfer",
					Token:  "MOCK_USDC",
					To:     "0xdeaddeaddeaddeaddeaddeaddeaddeaddeaddead",
					Amount: "5",
				},
			},
		}, nil
	}

	if m := swapIntentRe.FindStringSubmatch(text); len(m) == 2 {
		amount := m[1]
		return planschema.Plan{
			SchemaVersion: "1",
			Summary:       fmt.Sprintf("Swap %s MOCK_USDC to MOCK_ETH", amount),
			Steps: []planschema.Step{
				{
					Action:  "approve",
					Token:   "MOCK_USDC",
					Spender: "MockSwapRouter",
					Amount:  amount,
				},
				{
					Action:         "swap",
					TokenIn:        "MOCK_USDC",
					TokenOut:       "MOCK_ETH",
					AmountIn:       amount,
					MinAmountOut:   "0.009",
					MaxSlippageBps: 100,
				},
			},
		}, nil
	}

	if m := transferIntentRe.FindStringSubmatch(text); len(m) == 2 {
		amount := m[1]
		return planschema.Plan{
			SchemaVersion: "1",
			Summary:       fmt.Sprintf("Transfer %s MOCK_USDC to allowlisted recipient", amount),
			Steps: []planschema.Step{
				{
					Action: "transfer",
					Token:  "MOCK_USDC",
					To:     "0x1111111111111111111111111111111111111111",
					Amount: amount,
				},
			},
		}, nil
	}

	return planschema.Plan{}, fmt.Errorf("unsupported intent")
}
