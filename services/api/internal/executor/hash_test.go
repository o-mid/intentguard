package executor

import "testing"

func TestPayloadHash_ignoresKeyOrderAndSpacing(t *testing.T) {
	a := []byte(`{"action":"approve","token":"MOCK_USDC","spender":"MockSwapRouter","amount":"1"}`)
	b := []byte(`{ "amount": "1", "spender": "MockSwapRouter", "token": "MOCK_USDC", "action": "approve" }`)
	if PayloadHash(a) != PayloadHash(b) {
		t.Fatalf("hash mismatch: %s vs %s", PayloadHash(a), PayloadHash(b))
	}
}
