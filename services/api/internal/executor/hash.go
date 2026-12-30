package executor

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// PayloadHash is the hex SHA-256 of canonical JSON for the stored step payload.
// Canonical form survives a Postgres jsonb round trip.
func PayloadHash(payload []byte) string {
	sum := sha256.Sum256(canonicalJSON(payload))
	return hex.EncodeToString(sum[:])
}

func canonicalJSON(payload []byte) []byte {
	var v any
	if err := json.Unmarshal(payload, &v); err != nil {
		return payload
	}
	out, err := json.Marshal(v)
	if err != nil {
		return payload
	}
	return out
}
