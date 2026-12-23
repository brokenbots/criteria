# Changelog

All notable changes to Criteria are recorded here.

## [Unreleased] — Adapter system v2 (protocol v2; clean break from v0.3.0)

**Headline**: The adapter system was rewritten end to end. Adapters are now
signed **OCI artifacts** pulled from any registry and pinned per workflow, the
wire **protocol is v2** (a hard cut — v1 adapters no longer load), and a single
term — "adapter" — is used throughout. Existing adapters were migrated in
parallel; artifacts track the **0.5.0** line (v2 is the *protocol* version, not a
product version). The release tag and date are finalized by the release gate.

### Install / distribution

- Add one-line POSIX shell installer (`install.sh`) served from the default
  branch; downloads signed release tarballs and installs `criteria` plus
  bundled adapters to `~/.local/criteria` (binary → `bin/`, adapters →
  `adapters/`).
- Release binaries are stamped with the exact release tag; a new
  `version-stamp-gate` release job fails the release if any shipped binary
  embeds a `-dirty` describe string or an empty version. Developer builds keep
  the git-describe stamp; the runtime image build fails closed without an
  explicit `CRITERIA_VERSION` (v0.5.24–v0.5.29 shipped `-dirty`-stamped
  binaries, which the `criteria_version` gate rejects).
- The `criteria/runtime` image now bundles adapter binaries where discovery
  looks: `~/.local/criteria/adapters/` with `CRITERIA_ADAPTERS` set in the
  image env, and no `~/.criteria` directory is created (which previously
  tripped the legacy root-adoption branch), so in-container runs use the
  bundled adapters instead of re-pulling from the registry. The image smoke
  (`docker-runtime-smoke`, wired into the RC/release image jobs) asserts
  in-container discovery and execution of the bundled noop adapter with no
  registry access; `examples/plugins/` moved to `examples/adapters/`.

### Adapter system rewrite

- **Sandbox network policy: enforced or refused, never silently dropped.** The
  bubblewrap soft alternative now refuses a launch loudly when the environment
  declares an exact `network { allow }` host:port list — the bwrap path
  replaces the in-process shim, so landlock port rules cannot enforce those
  lists there; this mirrors the existing `container`/`remote` refusal. On the
  bwrap path `allow = ["*"]` shares the network namespace and an absent/empty
  block keeps the launch network-isolated (`--unshare-net`). The sandbox
  config pointer `CRITERIA_SANDBOX_CONFIG_PATH` is now scrubbed from the
  adapter child's environment (the shim exec itself still receives the fresh
  path; the re-exec'd adapter does not).

### Engine / remote adapters

- **Peer mode for remote adapters (ADR-0007 Stage A).** New `criteria peer`
  subcommand: the engine-side peer supervisor runs as a container entrypoint,
  resolves and launches the adapter child itself, serves the full v2
  AdapterService contract plus PeerService supervision (`Supervise` /
  `Control`) on the phone-home connection, and streams typed
  process-lifecycle facts (spawned / exited / crash / flushed / heartbeat,
  gapless per-peer `event_seq`, at-least-once with dedup) to the host. The
  child survives host disconnects; terminal events are journaled (default
  4096 entries) and replayed first after reconnects so crash evidence
  survives the stream that died, and a delivered crash classification
  outranks host-side heuristics. Reconnect backoff is full-jitter
  (1s → 30s, `CRITERIA_PEER_BACKOFF_MIN/MAX`); supervision heartbeats fire
  every 30s while idle. Every `CRITERIA_REMOTE_*` variable is scrubbed from
  the adapter child's environment. The `remote` shim routes identity frames
  with `role: "peer"` to a pluggable peer acceptor after the unchanged
  mTLS → identity-pattern → digest → token gates — no UDS, and
  no workflow (HCL) change: peer vs the retired runner was a deployment
  choice negotiated during the handshake. New image
  `images/remote-adapters/Dockerfile.peer`
  packages it (entrypoint `/usr/local/bin/criteria peer`, fail-closed
  `CRITERIA_VERSION`, non-root uid 10001); deployment guide and manifests:
  [docs/adapter-remote-deployment.md → Peer mode](docs/adapter-remote-deployment.md).
  The runner + byte-bridge path (`criteria-adapter-remote-runner`, shim
  `setupUDS`/`bridgeAndDial`) was removed during this cycle (PR #551) — the
  shipped terminal state is peer-only, with the role-absent legacy dial
  shape accepted for compatibility and any other role rejected.

- **Adapter state declaration in InfoResponse (CRI-201).** Adapters can now
  declare their checkpointable session-state surface in the handshake:
  `InfoResponse.state` (`StateDescriptor` in
  `criteria-adapter-proto` v0.5.4+) carries `mode` (`none` — today's behavior,
  fresh start on every (re)spawn, and identical to an absent descriptor |
  `blob` — the engine stores the serialized state object on the adapter's
  behalf | `ref` — an opaque token to adapter-owned state, e.g. a harness
  session id), a required-for-blob/ref adapter-defined `schema` version tag
  (so a restore can reject a mismatched state shape instead of misinterpreting
  the bytes), an adapter-declared `max_bytes` cap on a single saved state
  object (0 = engine default, ~400 KiB; exceeding the cap fails the save
  loudly and fails the step — it is never truncated), and the expected save
  `granularity` (`per-step` | `per-turn` | `on-demand`; unknown values fall
  back to the engine's default save policy). The engine translates the
  descriptor into `AdapterInfo.State` at every handshake and re-captures it
  after a snapshot-restore relaunch; an unknown mode fails the handshake
  loudly rather than silently downgrading checkpointing. Adapters without a
  declaration behave exactly as before. The declaration is engine surface
  only: no checkpoint semantics land in any backing store (storage primitives
  stay with CRI-199; consumption is CRI-202).
- **SDK coordination point (CRI-201).** The wire surface lives in
  `criteria-adapter-proto` (engine bumped to v0.5.4-0.20260928); the
  four-layer bump order is engine (this change) → adapter SDK → adapter
  images → workflow image. `criteria-go-adapter-sdk` passes `InfoResponse`
  through unchanged, so an adapter can already declare state by setting the
  descriptor on its `Info` reply; a standalone SDK release re-exporting the
  descriptor rides the next adapter-image wave, and the lockfile needs no
  change (`sdk_protocol_version` stays 2 — the descriptor is an additive v2
  wire field).

- **Per-scope remote adapter isolation (CRI-115).** Remote environments gain an
  opt-in `per_scope_sessions = true` attribute. When enabled, the engine
  rotates a distinct accept token for each scope, persists it under the run data
  directory, and emits `provision_wanted` / `released` lifecycle events (with a
  token file reference, never the raw token) so an external reconciler can
  manage adapter pods. The shim keys handles by adapter type plus scope, so
  parallel subworkflow scopes using the same adapter type no longer collide.
  Default `false` preserves byte-identical run-wide behavior and requires no
  workflow changes.
- **Pinned image reference on provision_wanted (CRI-214 M14).** The
  `provision_wanted` lifecycle event now carries `image_reference` — the
  lockfile-pinned `container_image.ref` for the adapter, resolved through the
  same effective-pin-set rule as the existing `digest`. An adapter whose
  lockfile entry has no `container_image` block (binary-only adapters) leaves
  the field empty rather than synthesizing an image, and `released` events
  never carry one. Existing consumers ignore the unknown key; a pod builder can
  now pull the pinned image directly instead of guessing from the adapter kind.
- **SDK coordination point.** `criteria-go-adapter-sdk` is bumped to v0.5.3.
  The in-tree remote runner (since removed in PR #551) forwarded
  `CRITERIA_REMOTE_SCOPE` in its
  handshake, but the SDK's public `ServeRemote` does not yet expose a scope
  field. The standalone `criteria-adapter-shell` and `criteria-adapter-copilot`
  releases must pick up SDK v0.5.4+ (or an equivalent scope-aware SDK version)
  and forward the scope before per-scope isolation can be used with those
  adapters.
- **Adapter-tools example (CRI-176).** `examples/adapter_tools/` runs the
  adapter-tools story end to end in two self-contained variants: a caller noop
  adapter tool-calling a data-ish callee noop in its outputs-passthrough mode,
  and the mcp adapter consumed as a resource against the scripted echo fixture
  server over stdio (no network). The noop conformance fixture gains the
  tool-call mode (caller and callee halves, with typed `tool_call_result`
  replies correlated on its `Permissions` stream) and is exercised by the new
  `make example-adapter-tools` smoke target; `make validate` covers both
  example workflows.

- **OCI-based distribution.** Adapters publish as multi-platform OCI artifacts
  (per-platform binary blobs + an `adapter.yaml` manifest) to any OCI-compliant
  registry. No central registry; adapters are referenced by `source` + `version`.
- **Per-workflow lockfile.** `.criteria.lock.hcl` pins every referenced adapter by
  digest and records the signer identity, for run-to-run reproducibility.
  Populated by `criteria adapter lock`.
- **Signing & verification.** cosign signatures attached as OCI referrers, with
  the **lockfile as the trust anchor**: `lock` pins the signer and
  `pull`/`compile`/`apply` re-verify against the pin (a changed signer is a
  `SignerChanged` diff). **Keyless** (Sigstore/Fulcio OIDC) is the default CI
  path — signatures are now recorded in the **Rekor transparency log** and shipped
  as a Sigstore bundle, so they remain verifiable after the ephemeral Fulcio
  certificate expires; an adapter signed by its own repo's CI verifies with no
  per-consumer config. **Explicit Ed25519 keys** are supported for offline/
  enterprise trust via a `trusted_key` config (`~/.criteria/trust.hcl`, a
  workflow-dir `trust.hcl`, or `--trusted-key`). A uniform unsigned-override
  (`--allow-unsigned` / `CRITERIA_ALLOW_UNSIGNED`) and the workflow-level
  `verification = "strict" | "warn" | "off"` attribute are honored across
  `pull`/`lock`/`compile`/`apply`. The effective default is `warn` during the
  signing-completion transition and returns to `strict` once keyless verification
  is confirmed in CI.
- **Signature payload digest binding enforced.** Verification now requires the
  simple-signing payload's `critical.image.docker-manifest-digest` to match the
  artifact digest under verification — the referrer record in the local, writable
  OCI layout is not a trust anchor on its own, so a real signature for digest A
  re-attached to artifact B no longer verifies. A signature manifest carrying no
  simple-signing payload layer is a hard error; the "first blob that exists"
  fallback is gone. Signatures whose payload lacks the digest field stop
  verifying; migrate by re-publishing the adapter (`criteria adapter publish`
  writes the binding).
- **New `criteria adapter` CLI group:** `pull`, `lock`, `list`, `info`, `where`,
  `remove`, `prune`, `dev`, `publish`. `publish` supports `--keyless`,
  `--sign-key`, and `--image` (record an already-pushed runnable container image).
- **Environment block expanded.** New types `sandbox` (Linux namespaces + landlock
  + seccomp, or bubblewrap; macOS `sandbox-exec`), `container` (docker/podman), and
  `remote` (phone-home) join `shell`, with policy fields (`policy_mode`, `sandbox`,
  `filesystem`, `network`, `secrets`, `resources`, `os`).
- **Lifecycle operations.** Protocol v2 adds Pause/Resume, Snapshot/Restore, and
  Inspect, driven by the host and exercised by the shared conformance suite.
- **Secrets channel.** Declared secrets resolve through a provider stack and flow
  over a dedicated channel (never `config`/process env), with automatic log
  redaction and compile-time taint propagation.
- **Three SDKs** with consistent helper APIs and single-binary builds —
  TypeScript (Bun), Python (Nuitka), Go — each in its own repo, plus starter
  templates and a reusable `publish-adapter` action.
- **Tool-call budget.** New `policy { max_tool_calls = N }` (KB-58; engine
  default 100) bounds the total nested adapter→adapter tool calls per caller
  session, alongside `max_tool_depth`. An exhaustive caller fails typed
  `budget_exhausted`; every budget denial is audited and the run continues.
  Host-local tool-resource callees referenced through a step's `tools`
  grants (never a step target) now resolve inside parallel per-scope remote
  iterations by borrowing the parent session's verified records.
- **Typed run outputs on the wire (KB-141).** `RunOutputs.Output` gains
  `google.protobuf.Value typed_value` (field 4, additive), populated from the
  native cty value at emit time so typed consumers read structure directly
  instead of JSON-parsing the string render. The `value` field (field 2) is
  redefined display-only (log/UI render; not a machine contract). The engine
  sink path now carries `*pb.RunOutputs_Output` structs end to end, the
  redacting sink redacts `typed_value` structurally (string leaves and object
  keys; numbers/bools pass through; unknown renders null), plus
  name/value/declared_type, and the SDK conformance suite pins the typed
  round-trip (`RunOutputsTypedRoundTrip`). Cross-repo: the castle run-viewer
  read of outputs is covered by the card-119 seam contract and lands
  castle-side in the same window.
- **Session fate at subworkflow re-entry (ADR-0014 D3, KB-382).** Adapter
  instances take a new instance-level attribute `continuation = "reuse" |
  "fresh"`: `"fresh"` releases the per-scope session at every subworkflow body
  exit (close + unregister + tombstone, that instance only — the KB-257
  detach path keeps serving everything else), so a callee re-entry opens a
  new conversation instead of silently inheriting the parent's
  conversation; `"reuse"` is byte-identical to today's detach behavior. The
  compile pass additionally enforces the re-entry rule: any adapter instance
  declared in both a parent graph and its callee subworkflow must declare the
  same `continuation` on both sides — undeclared or conflicting re-entry
  declarations are a hard validation error instead of a silent fate choice.
  Values outside `"reuse"`/`"fresh"` are rejected at compile. Per ADR-0014
  D3's 2026-11-08 ruling (recorded in the ADR), a future per-call config
  change forces a fresh session and per-call config on a `reuse` instance is
  a compile error, retiring the r2/r3-style never-opened-instance workaround
  by construction.
- **Crash classification from the supervision journal only (ADR-0014 M5,
  KB-380).** `classifySessionCrash` no longer matches error text: a crashed
  adapter session classifies from a `CrashClassified`-shaped supervision
  fact — journal delivery from the peer (or the in-process supervisor) —
  and otherwise only from structurally-known terminal state (watchdog stall
  verdicts and process exits). The legacy string-matching arms on transport
  shapes ("transport is closing" / "unavailable" / "broken pipe" / "eof" /
  "terminated"), the process-exit-as-proxy fallthrough for remote composite
  handles, and the legacy-runner compat class they existed for are deleted;
  the transport-loss shape on a genuinely-dead phone-home connection now
  arrives as the journal's `CrashReasonTransportClosed` fact, so KB-246
  re-entry and session-crash recovery behavior is unchanged for supervised
  peers. A grep gate pins the deletion: adapterhost sources carry no
  string-matching crash arms. As a deliberate consequence of the new
  classification source, every lost peer conn now classifies a crash fact —
  `CrashReasonTransportClosed` (or `CrashReasonChildRunLost` when a child
  run was in flight) synthesized from the session's conn knowledge when the
  journal holds no terminal — so the KB-246 recreate window and respawn
  recovery cover a dead peer conn even when its supervision journal never
  delivered a terminal record.

### Directory layout (XDG base directories)

Criteria no longer reads or writes a legacy `~/.criteria` directory under any
circumstances: the existence-based adoption that turned a pre-existing (or
attacker-created) `~/.criteria` into the trust-anchor location is deleted.
When no app override is set, config, state, and cache root independently at
the XDG base directories:

| Category | Location (default) |
|---|---|
| State (runs, checkpoints, approvals, audit, remote tokens) | `$XDG_STATE_HOME/criteria` → `~/.local/state/criteria` |
| Config (`config.hcl`, `trust.hcl` — the trust anchor) | `$XDG_CONFIG_HOME/criteria` → `~/.config/criteria` |
| Cache (`cache/oci`, `cache/workflows`, `cache/sigstore`) | `$XDG_CACHE_HOME/criteria` → `~/.cache/criteria` |
| Adapter binaries (filesystem discovery, `install.sh` target) | `~/.local/criteria/adapters` (unchanged) |

Non-absolute XDG values are ignored per the XDG spec. `CRITERIA_HOME`
remains the app override and keeps the whole tree (config/trust/state/cache +
`adapters/`) rooted in a single directory, followed by the deprecated
`CRITERIA_STATE_DIR` alias (honored only when `CRITERIA_HOME` is unset).

### Breaking changes

- v1 adapters no longer load; rebuild against the v2 SDKs.
- `adapter` blocks require `source` (+ optional `version`); name-only discovery is
  gone. Workflows referencing OCI adapters need a committed `.criteria.lock.hcl`.
- Secrets move from the `config` map to a `secrets { … }` block / `secret_input`;
  interpolating a secret-tagged value into `config`/`input` is a compile error.
- The in-tree `copilot` and `shell` adapters were extracted to their own repos and
  are pulled like any other adapter.
- The legacy `~/.criteria` root is gone: it is never adopted (existence-based
  or otherwise), never read, and never written. Data written to the old
  location by a previous release does not migrate automatically.
- `criteria run` — the deprecated alias for `criteria apply --server` — is
  removed, together with the `CRITERIA_WORKFLOW` environment variable that fed
  its `--workflow` flag (no other command reads it).

### Migration

See [docs/adapter-v2-migration.md](docs/adapter-v2-migration.md).

For the removed `criteria run` alias: use `criteria apply <wf> --server <url>`;
the server-mode flags are unchanged (`--server-codec`, `--server-tls`,
`--tls-ca`, `--tls-cert`, `--tls-key`, `--name`, `--var-file`), and the workflow
path is always passed positionally — `CRITERIA_WORKFLOW` no longer supplies it.

For the directory-layout change: set `CRITERIA_HOME=$HOME/.local/criteria` to
keep a single tree for state/config/cache at the pre-v0.6 default location,
copy an existing `trust.hcl` from the old root to
`$XDG_CONFIG_HOME/criteria/trust.hcl` when you rely on global trust anchors,
and move (or let re-populate) `cache/` and `runs/` — nothing under the old
`~/.criteria` layout is read anymore. Adapter binaries installed by
`install.sh`/`make install` stay at `~/.local/criteria/adapters`.

### Variable overrides

- `--var` values are now preserved as raw text by the CLI and parsed/converted only once the workflow's declared variable type is known. String variables receive the exact text supplied (`--var payload={"a":1}` passes the JSON text verbatim), while `list`, `map`, and `object` variables are parsed as HCL expressions and converted to the declared type.
- `--var-file` JSON and HCL files may now supply structured values (`list`, `map`, `object`) in addition to scalars.
- `optional()` attributes inside `object({...})` variable type constraints are now honored when applying overrides from `--var`/`--var-file` and from parent `subworkflow` input bindings.
- `OnVariableSet` events now report the converted run-scope value and emit `(sensitive)` for variables declared with `secret = true`.
- Malformed `--var`/`--var-file` scalar values (e.g. `--var retries=3abc` for a `number` variable, or `--var flag=yes` for a `bool` variable) now abort the run with a clear error instead of being silently accepted or defaulted. Number overrides use the same strict parsing as other variable-override paths, preserving arbitrary precision for integer literals.

## [v0.3.0] — 2026-05-06 — Phase 3: HCL/runtime rework, subworkflow features, clean break from v0.2.0

**Headline**: Clean break from v0.2.0: HCL language rework, subworkflows first-class, automatic adapter lifecycle, parallel execution, shared variables, top-level outputs, and environment blocks. **All v0.2.0 workflows must be updated before running on v0.3.0.**

### Phase 3 workstreams completed (W01–W19; W20 skipped)

**W01 — Lint baseline burn-down.** Lint baseline reduced to 21 entries (down from 50+); no `errcheck` or `contextcheck` entries per architectural contract. Coverage floors raised: `internal/cli` ≥65%, `internal/engine` ≥80%, `internal/plugin` ≥70%, `workflow` ≥75%, `sdk` ≥75%, `sdk/conformance` ≥80%. Maintainability and Tech Debt grades lifted from C+ to B.

**W02 — Split CLI apply.** `internal/cli/apply.go` split into focused: `apply.go` (entry point), `apply_compile.go`, `apply_execute.go`. No behavior change.

**W03 — Split compile steps.** `workflow/compile_steps.go` split by step-kind lines into `compile_step_foreach.go`, `compile_step_workflow.go`, `compile_step_approval.go`, `compile_step_wait.go`. No behavior change.

**W04 — Server-mode apply test coverage.** Transport `server/` package coverage raised from 63.4% to 70%; previously 0% functions (`executeServerRun`, `runApplyServer`, `setupServerRun`, `drainResumeCycles`) now at ≥60% each.

**W05 — Tracked roadmap artifact.** `docs/roadmap/phase-2-summary.md` replaces local `~/.claude/...` plan reference. Phase 2 and earlier phases have permanent summary documents.

**W06 — Release process integrity.** Added `tag-claim-check` CI job validating that claimed tags in CHANGELOG, README, and release-notes match remote; workflow produces per-os/arch tarballs, runtime image, and cosigned SHA256SUMS on tag push. Real release workflow (was previously RC-only).

**W07 — Local variables and compile-time fold.** New `local "<name>" { value = ... }` block for compile-time constants. Compile pass folds `local.*` references and reports undeclared `var.*` as errors (no runtime inference). `file()` function broadened for more use cases.

**W08 — Schema unification.** Removed `WorkflowBodySpec` complexity; subworkflows ARE Specs. Implicit cross-scope `Vars` aliasing removed (`childSt.Vars = st.Vars` pattern eliminated). Breaking: undeclared variable references now compile errors instead of runtime nil-coercion.

**W09 — Top-level output block.** New `output "<name>" { type = ..., value = ... }` block at workflow root. Emitted as `run.outputs` event. Replaces step-only output model. Full type system (number, string, list(string), etc.).

**W10 — Environment block.** New `environment "<type>" "<name>" { variables = { ... } }` declaration; injected into adapter subprocess via env vars. Shell adapter passes as `VAR=value` in command environment.

**W11 — Agent to adapter hard rename.** **Breaking.** `agent "name"` block → `adapter "<type>" "<name>"` block. `step.agent = "name"` → `step.target = adapter.<type>.<name>`. Proto field rename `agent_name` → `adapter` (field number stable). Wire contract updated.

**W12 — Adapter lifecycle automation.** **Breaking.** `lifecycle = "open"|"close"` step attribute removed. Adapters now auto-open at scope start, auto-close on exit (LIFO). Closes managed exclusively by engine; explicit step-level control removed. Improves safety; enables session pooling in future.

**W13 — First-class subworkflow block.** New `subworkflow "<name>" { source = "path" }` top-level block. Inline `step.workflow { ... }` and `step.workflow_file = ...` removed. **Breaking.** Subworkflows resolved at compile time via `SubWorkflowResolver` interface; CLI wired via `--subworkflow-root` flag.

**W14 — Universal step target.** **Breaking.** Unified `step.target = adapter.<type>.<name> | subworkflow.<name>` (replaces `step.adapter`, `step.workflow`, `step.agent`, `step.type`). Bareword adapter references and `type = "workflow"` removed.

**W15 — Outcome block with return and output projection.** **Breaking.** `outcome "name" { next = ..., output = {...} }` replaces `transition_to`. Reserved `return` outcome for early exit. `outcome.output` projection on matched outcomes. `default_outcome` attribute for fallthrough. Full type preservation through outcome outputs.

**W16 — Switch and if flow control.** **Breaking.** `branch { arm { ... } }` → `switch { condition { match = ..., next = ..., output = {...} } }`. `if` deferred to Phase 4. Condition outputs preserved; each arm is independent state transition.

**W17 — Directory-mode modules and workflow header.** **Breaking.** Single-file entry point removed; directory-only mode (all .hcl files in directory merged into module). Workflow-level attributes now wrapped in `workflow "<name>" { ... }` block (was: bare top-level `name`, `version`, `initial_state`, `target_state`).

**W18 — Shared variable block.** New `shared_variable "<name>" { type = ..., initial = ... }` block. Mutable scoped state locked by engine during concurrent step iterations. RPC `SetSharedVariable` deferred (in-memory implementation complete). Enables multi-iteration coordination.

**W19 — Parallel step modifier.** New `parallel = [list]` attribute on steps. Each iteration independent; results merged by outcome. Built-in `each.value`, `each.index` binding. Adapter sessions are per-iteration. Fully concurrent with race detector clean.

**W20 — Implicit input chaining (SKIPPED).** Deferred to Phase 4 due to architecture concerns about failed plan risk. Default `step.input` to previous step output deferred.

### Breaking changes (from v0.2.0)

Every entry below is a **hard error** on v0.3.0+ if used:

- **`agent` block** (removed): Use `adapter "<type>" "<name>" { ... }` instead.
- **`step.agent` attribute** (removed): Use `step.target = adapter.<type>.<name>` instead.
- **`step.adapter` attribute** — **Both forms removed**:
  - `step.adapter = "shell"` (bare type) → declare `adapter "shell" "default" { config { } }` then `step.target = adapter.shell.default`.
  - `step.adapter = "shell.default"` (quoted string) → same as above.
- **`step.lifecycle` attribute** (removed): Lifecycle is automatic. Remove the attribute.
- **`step.workflow { ... }` inline block** (removed): Use top-level `subworkflow` block instead.
- **`step.workflow_file` attribute** (removed): Use top-level `subworkflow` block instead.
- **`step.type = "workflow"` attribute** (removed): Use `step.target = subworkflow.<name>` instead.
- **`branch { arm { ... } }` block** (removed): Use `switch { condition { ... } }` instead.
- **`transition_to` attribute** (removed everywhere): Use `next` in `outcome` blocks instead.
- **Top-level workflow attributes outside `workflow` block** (removed): Wrap in `workflow "<name>" { version = ..., initial_state = ..., target_state = ... }` block.

### Migration guide: v0.2.0 → v0.3.0

#### Adapter model

**v0.2.0:**
```hcl
agent "reviewer" {
    adapter = "copilot"
    config { reasoning_effort = "high" }
}
step "review" {
    agent = "reviewer"
    input { ... }
    outcome "approved" { transition_to = "deploy" }
}
```

**v0.3.0:**
```hcl
adapter "copilot" "reviewer" {
    config = { reasoning_effort = "high" }
}
step "review" {
    target = adapter.copilot.reviewer
    input = { ... }
    outcome "approved" { next = "deploy" }
}
```

#### Outcomes and transitions

**v0.2.0:**
```hcl
outcome "success" { transition_to = "next_state" }
outcome "failure" { transition_to = "error_state" }
```

**v0.3.0:**
```hcl
outcome "success" { next = "next_state" }
outcome "failure" { next = "error_state" }
outcome "custom" { next = "return" }  # Early exit with reserved "return"
```

#### Subworkflows

**v0.2.0:**
```hcl
step "run_sub" {
    type = "workflow"
    workflow_file = "subworkflows/process.hcl"
}
```

**v0.3.0:**
```hcl
subworkflow "process" {
    source = "./subworkflows/process"  # Directory mode
}
step "run_sub" {
    target = subworkflow.process
}
```

#### Branching

**v0.2.0:**
```hcl
branch "decide" {
    arm "if_approved" {
        match = condition.value == "yes"
        transition_to = "deploy"
    }
    arm "if_rejected" {
        match = condition.value == "no"
        transition_to = "closed"
    }
    default { transition_to = "review" }
}
```

**v0.3.0:**
```hcl
switch "decide" {
    condition "approved" {
        match = condition.value == "yes"
        next = "deploy"
    }
    condition "rejected" {
        match = condition.value == "no"
        next = "closed"
    }
    condition "default" {
        match = true
        next = "review"
    }
}
```

#### Workflow structure

**v0.2.0:**
```hcl
workflow "myflow" {
    version = "0.1"
    initial_state = "start"
    target_state = "end"
}
# Steps, states at top level
```

**v0.3.0:**
```hcl
workflow "myflow" {
    version = "0.1"
    initial_state = "start"
    target_state = "end"
}
# Steps, states at top level (no change)
# BUT: workflow must be in a directory with only .hcl files
```

### New features

- **Parallel execution**: `parallel = [list]` modifier on steps. Full concurrency, per-iteration adapter sessions, race-clean.
- **Shared variables**: `shared_variable` block for mutable scoped state. Engine-locked during concurrent iterations.
- **Top-level outputs**: `output` blocks with full type system. Emitted as `run.outputs` event.
- **Local variables**: `local` blocks for compile-time constants. Undeclared `var.*` are now errors.
- **Environment blocks**: `environment "<type>" "<name>"` for subprocess environment injection.
- **Subworkflows first-class**: `subworkflow` block replaces inline/attribute model.
- **Outcome output projection**: `outcome.output` carries data through transitions. Reserved `return` outcome.
- **Automatic adapter lifecycle**: Adapters open/close automatically; no explicit lifecycle control.
- **Directory-mode modules**: Single-file entry point removed; workflows must be in directories.
- **Workflow header block**: Attributes like `version`, `initial_state` now inside `workflow` block.

### SDK / Wire contract changes

- **Proto**: `pb.StepEntered.adapter` field (replaces `agent_name`, field number 2 unchanged for wire format).
- **SDK**: `SubWorkflowResolver` interface for pluggable subworkflow resolution.
- **Events**: New `run.outputs` event payload emitted at terminal state.
- **Fields**: `pb.Step.target` (new universal target) replaces `step.adapter`, `step.agent`, `step.workflow*`.

### Removed surface (clean break)

**HCL syntax no longer accepted:**
- Top-level `agent` block and `step.agent` attribute.
- `step.adapter` (both quoted-string and type-only forms).
- `step.lifecycle` attribute.
- Inline `step.workflow { ... }` and `step.workflow_file` attribute.
- `type = "workflow"` on steps.
- `branch` block and `arm` sub-block.
- `transition_to` attribute (everywhere).
- Top-level workflow attributes (`name`, `version`, `initial_state`, `target_state`) outside `workflow` block.
- Implicit cross-scope `Vars` aliasing.
- Single-file workflow entry point (directory-only now).

### Behavior changes

- Adapters open on scope entry, close on scope exit (LIFO). No explicit lifecycle control.
- Implicit cross-scope variable aliasing removed; all variable references must be in-scope.
- Workflows must be directories (all .hcl files merged); single .hcl files rejected.

### Tests and examples

- New example: `examples/phase3-marquee/` demonstrates all Phase 3 features (parallel, outputs, lifecycle, environment).
- Conformance suite: New `LifecycleAutomatic` test for adapter session events.
- All Phase 3 examples validated and working.

### Release artifacts

- Per-os/arch tarballs (linux/amd64, linux/arm64, darwin/amd64, darwin/arm64, windows/amd64).
- `criteria-runtime-v0.3.0.tar` (Docker runtime image).
- `SHA256SUMS` with cosign signature.
- GitHub Release with all artifacts and signed checksums.

## [v0.2.0] — 2026-05-02 — Phase 1 + Phase 2 combined release
- **Backward compatibility**: Wire format is stable (same field number). Readers upgrade automatically; writers must rebuild. Considered a **minor** version bump for pre-1.0 projects.

## [v0.2.0] — 2026-05-02

### Headline: combined Phase 1 (stabilization) + Phase 2 (maintainability + unattended MVP + Copilot tool-call finalization)

This is the first tag pushed to remote since `v0.1.0`. It bundles two phases of work that merged into `main` over April–May 2026 but were never separately tagged. Earlier project documentation referenced `v0.2.0` as if it had shipped at the Phase 1 close; that tag had not been pushed at that time and is created here at HEAD with the combined Phase 1 + Phase 2 scope.

#### Phase 1 — Stabilization (W01–W11, closed 2026-04-29)

Hardening CI, adopting a per-workstream lint burn-down contract, sandboxing the shell adapter, shipping coverage/benchmark/GoDoc baselines, and unblocking four user-reported gaps.

- **P1-W01** — Deterministic CI: `go test -count=2` in CI (`goleak` for goroutine-leak checks). Flaky race in `internal/engine` and `internal/plugin` eliminated.
- **P1-W02** — golangci-lint adoption with `.golangci.baseline.yml` and a per-workstream burn-down contract. `make lint-go` is now a hard PR gate.
- **P1-W03** — God-function refactor: `resumeOneRun`, `copilotPlugin.Execute`, `Engine.runLoop`, and `runApplyServer` each split into ≤ 50-line single-concern helpers. No behavior change.
- **P1-W04** — Oversized-file splits in `workflow/compile.go`, `internal/adapter/conformance/`, and `internal/transport/server/`. No behavior change.
- **P1-W05** — Shell adapter first-pass hardening: configurable allow/deny list, PATH restriction, env-var filtering. `CRITERIA_SHELL_LEGACY=1` opt-out available *(removed in this same release by P2-W10 below)*.
- **P1-W06** — Coverage thresholds (`internal/cli` ≥ 60%, `internal/run` ≥ 60%, `cmd/criteria-adapter-mcp` ≥ 50%), benchmark baselines, and GoDoc on all public packages.
- **P1-W07** — `file()`, `fileexists()`, `trimfrontmatter()` HCL expression functions. `CRITERIA_FILE_FUNC_MAX_BYTES` and `CRITERIA_WORKFLOW_ALLOWED_PATHS` env-var controls.
- **P1-W08** — Multi-step `for_each` iteration bodies (top-level `for_each "name" { ... }` block). **Superseded within Phase 1 by P1-W10**; the user story remains satisfied via P1-W10's step-level model.
- **P1-W09** — Copilot `reasoning_effort` no longer silently dropped; per-step override semantics; targeted diagnostic for misplaced agent-config fields.
- **P1-W10** — `for_each` and `count` are now step-level fields (any step type); new `type = "workflow"` step holds a nested workflow body inline or via `workflow_file`; indexed outputs (`steps.foo[i]` / `steps.foo["k"]`); full `each.*` bindings (`value`, `key`, `_idx`, `_first`, `_last`, `_total`, `_prev`); `on_failure = "abort"|"continue"|"ignore"`; explicit `output { name=...; value=... }` blocks for encapsulation. **Removes** the P1-W08 top-level `for_each` block syntax — existing P1-W08 workflows must migrate to step-level `for_each`.
- **P1-W11** — Phase 1 cleanup gate.

#### Phase 2 — Maintainability + unattended MVP + Copilot tool-call finalization (W01–W15, closed 2026-05-02)

Lifting Maintainability and Tech Debt from C+/C toward B, the smallest set of capabilities that allow unattended end-to-end execution (local-mode approval + per-step `max_visits`), replacing the Copilot adapter's brittle prose-parsed outcome with a structured `submit_outcome` tool call, establishing Docker as the interim runtime sandbox, honoring the `CRITERIA_SHELL_LEGACY=1` removal commitment, and absorbing five deferred user-feedback items (UF#02, UF#03, UF#05, UF#06, UF#08).

Two original Phase 2 workstreams were cancelled on 2026-04-30:

- **P2-W05** (`SubWorkflowResolver` CLI wiring) — deferred to Phase 3. The compile-time gap remains a known forward-pointer; the example `examples/workflow_step_compose.hcl` does not ship with this release.
- **P2-W11** (reviewer outcome aliasing — host-side `outcome_aliases` HCL block) — cancelled. UF#03 is now addressed at the source by P2-W14 + P2-W15 below.

Active set:

- **P2-W01** — Lint baseline mechanical burn-down (gofmt/goimports/unused; reclassify proto-generated `revive`).
- **P2-W02** — Lint CI gate (baseline-stays-flat enforcement via `tools/lint-baseline/cap.txt`).
- **P2-W03** — Split `copilot.go` (793 LOC) into focused siblings; Copilot permission-kind alias (UF#02).
- **P2-W04** — `~/.criteria/` directory mode hardened to `0o700`.
- **P2-W06** — Local-mode approval and signal wait via `CRITERIA_LOCAL_APPROVAL` (UF#05).
- **P2-W07** — Per-step `max_visits` to bound runaway loops (UF#08).
- **P2-W08** — Contributor on-ramp: `docs/contributing/your-first-pr.md`, `good-first-issue` labels, numeric Phase 2 contributor goal in PLAN.
- **P2-W09** — VS Code dev container + operator runtime image (`Dockerfile.runtime`) as the interim runtime sandbox.
- **P2-W10** — `CRITERIA_SHELL_LEGACY=1` shell-sandbox opt-out **removed**, honoring the v0.2.0 threat-model commitment. Setting the env var no longer affects sandbox enforcement.
- **P2-W12** — Adapter lifecycle log clarity; new `OnAdapterLifecycle` sink hook (UF#06).
- **P2-W13** — Release-candidate artifact upload on PRs marked `release/*` or with `-rc<N>` titles.
- **P2-W14** — Copilot tool-call wire contract: additive `pb.ExecuteRequest.allowed_outcomes` (field 4); SDK bump per [sdk/CHANGELOG.md](sdk/CHANGELOG.md).
- **P2-W15** — Copilot `submit_outcome` adapter: structured tool-call outcome finalization with 3-attempt reprompt; `result:` prose parsing **removed** (UF#03). **Behavior change** — invalid finalize / max-turns / permission-denied now return `failure` rather than `needs_review`.

### Migration notes

- **P1-W05**: Any shell workflow that relied on unrestricted PATH or broad env passthrough must migrate to explicit allow-lists. The `CRITERIA_SHELL_LEGACY=1` escape hatch existed in Phase 1 but is **removed** in this same release by P2-W10 — there is no transitional path on a single release boundary.
- **P1-W09**: `reasoning_effort` on a step that specifies no `model` now produces a diagnostic and the field is rejected (previously silently dropped). Fix: add a `model` field or move `reasoning_effort` to the agent config block.
- **P1-W10**: The P1-W08 top-level `for_each "name" { ... }` block syntax is removed. Migrate by moving `for_each` (with the list value) to the step declaration: `step "name" { for_each = [...]; ... }`.
- **P2-W10**: `CRITERIA_SHELL_LEGACY=1` is no longer recognized. The Phase 1 sandbox defaults are now unconditional. Audit existing shell workflows for unrestricted-PATH or env-passthrough assumptions before upgrading.
- **P2-W15**: Copilot adapter terminal outcomes are now derived from a structured `submit_outcome` tool call, not from `result:` prose. Workflows whose Copilot steps used an outcome name not declared in the workflow's `step.outcome` set will now finalize with `failure` (after three reprompt attempts) rather than `needs_review`. Declare every outcome the model is allowed to choose in the step's `outcome` blocks.

### Install

```sh
go install github.com/brokenbots/criteria/cmd/criteria@v0.2.0
```

Requires Go 1.26 or later.

[v0.2.0]: https://github.com/brokenbots/criteria/releases/tag/v0.2.0

## [v0.1.0] — 2026-04-27

### Headline: project renamed from Overseer to Criteria

Phase 0 of the post-separation cleanup closes with this release. The
key change is an ADR-0001-driven full brand rename. Everything visible
to users — binary names, env vars, module path, proto package, state
directory — has moved from the `overseer` namespace to `criteria`.

### New module path

```
github.com/brokenbots/criteria
```

All three Go modules (`root`, `sdk/`, `workflow/`) updated.

### Binary names

| Old | New |
|-----|-----|
| `overseer` | `criteria` |
| `overseer-adapter-noop` | `criteria-adapter-noop` |
| `overseer-adapter-copilot` | `criteria-adapter-copilot` |
| `overseer-adapter-mcp` | `criteria-adapter-mcp` |

### Environment variables

All `OVERSEER_*` variables renamed to `CRITERIA_*`:

| Old | New |
|-----|-----|
| `OVERSEER_PLUGINS` | `CRITERIA_PLUGINS` |
| `OVERSEER_PLUGIN` (handshake cookie) | `CRITERIA_PLUGIN` |
| `OVERSEER_COPILOT_BIN` | `CRITERIA_COPILOT_BIN` |
| `OVERSEER_SERVER` | `CRITERIA_SERVER` |
| `OVERSEER_RUN_ID` | `CRITERIA_RUN_ID` |
| `OVERSEER_EVENTS_FILE` | `CRITERIA_EVENTS_FILE` |
| `OVERSEER_STATE_DIR` | `CRITERIA_STATE_DIR` |

### State directory

Local run state moved from `~/.overseer/` to `~/.criteria/`.

To migrate existing run state:

```sh
mv ~/.overseer ~/.criteria
```

### Proto package

```
overseer.v1  →  criteria.v1
```

Generated Go bindings: `sdk/pb/criteria/v1/`.
Connect service name: `criteria.v1.CriteriaService`.

### What else shipped in Phase 0

- **W02** — README and CONTRIBUTING rewrites for general-purpose audience.
- **W03** — Public plugin-author SDK (`sdk/pluginhost`) extracted from
  `internal/plugin/`; external authors no longer need to import internal packages.
- **W04** — Shell adapter sandboxing: configurable allow/deny list, PATH
  restriction, and env-var filtering.
- **W05** — Copilot adapter E2E suite in the default test lane.
- **W06** — Standalone third-party plugin example (`examples/plugins/greeter`)
  demonstrating the `sdk/pluginhost` public API.
- **W07** — LICENSE (MIT), SECURITY.md, CODEOWNERS, issue/PR templates,
  Dependabot config.

### Install

```sh
go install github.com/brokenbots/criteria/cmd/criteria@v0.1.0
```

Requires Go 1.26 or later. Note: the GitHub repository rename from
`brokenbots/overseer` to `brokenbots/criteria` is a pending operator
action; GitHub serves redirects from the old URL.

### SDK conformance note

The in-repo conformance suite (`sdk/conformance`) passes against the
in-memory reference Subject. Cross-repo conformance against the
orchestrator-side implementation is transiently affected until the
orchestrator's paired rename PR lands — tracked separately and does
not block this release.

[v0.1.0]: https://github.com/brokenbots/criteria/releases/tag/v0.1.0
