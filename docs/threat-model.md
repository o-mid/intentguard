# Threat model

Scope: local demo stack (Flutter → Go API → Postgres → Anvil mocks). Not a mainnet custody system.

## Assets

| Asset | Why it matters |
|-------|----------------|
| User JWT session | Access to that user’s intents/plans |
| Plan step payloads | What gets ABI-encoded and sent |
| Payload hash | Binds a human approve to the bytes the user loaded |
| Executor private key | Signs Anvil txs (demo key only) |
| Policy config | Spend caps, allowlists |

## Threats and controls

| Threat | Control |
|--------|---------|
| Prompt injection → evil calldata | Schema allowlist of actions/fields; executor encodes from stored structured steps, never raw model hex |
| Injected intent text driving a mock plan | Mock planner matches anchored fixtures; extra clauses do not plan |
| Infinite / unbounded approve | Schema + policy reject (`unlimited`, uint256 max, over-cap amounts) |
| Unknown spender | Policy `bad_spender`; executor resolves only `MockSwapRouter` |
| Transfer to attacker address | Recipient allowlist (`bad_recipient`) |
| Approve with no payload binding | `/approve` requires `payload_hash` |
| Payload changed after the plan was loaded | Recomputed hash must match the submitted hash |
| Silent auto-execution | Per-step human approve required; no agent loop |
| Skip ahead in step order | Executor enforces prior steps succeeded |
| Replay / double-submit step | Step claim + recorded tx hash; succeeded steps return the same result |
| Planner outage / garbage JSON | Timeout + one retry → `planner_unavailable`; invalid JSON does not execute |
| Policy bypass via client | Caps and allowlists enforced at plan time and again at execute |
| Key theft from repo/demo | Document Anvil account #0 as local-only; never use on real networks |
| Cross-user plan access | Plans loaded by id scoped to authenticated user |

## Explicit non-goals

- Mainnet, real DEX liquidity, MEV, bridges
- Custodial key management / MPC
- Production LLM cost controls or multi-tenant isolation beyond JWT + Postgres row ownership
- Treating the model as a trusted planner
- Refresh-token rotation (`/auth/refresh` is not implemented)

## Residual risk

A compromised API process or leaked Anvil key can move demo tokens on the local chain. Treat compose credentials and `EXECUTOR_PRIVATE_KEY` as disposable local secrets.

A malicious client that already holds the user’s JWT can submit the current payload hash. Binding stops a swap of the stored bytes after the client loaded the plan. It does not replace authentication.
