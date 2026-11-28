# opencode.md

How this repository was built with [opencode](https://opencode.ai), and what that
agent actually changed. Written for contributors who want to review, replay or
extend the work.

## What opencode is

opencode is a terminal agent harness: a CLI/TUI that gives a coding model a
restricted tool set (read/write/edit files, run shell commands, search, spawn
sub-agents) and executes a task end to end. It runs against a working directory
— here, a full checkout of this repository — and every change it makes lands as
ordinary files and git commits that a human reviews like anyone else's pull
request.

## How this repo was produced

The repository started as a clone of an upstream AGPL-3.0 project at commit
`3cb06383fd99ffe7686abe1d375de11da7cfad54` (recorded in [UPSTREAM.txt](UPSTREAM.txt)).
An opencode session then executed a fixed sequence of phases, one commit per
phase, with a hard rule: **on a failed step, print the error, attempt the
documented fallback exactly once, then stop and report the failing phase** — no
improvised workarounds. Each phase was verified before the next began.

Constraints held throughout:

- `LICENSE` is byte-identical to upstream (md5 `eb1e647870add0502f8f010b19de32af`);
  upstream copyright headers were kept everywhere they existed.
- No credentials, tokens or private keys in any pushed file; a regex secret scan
  over tracked files ran before every push.
- No force-push, no history rewrite after the first push.
- Identity grep for the upstream product name returns zero outside `UPSTREAM.txt`.

### Phase ledger

| Phase | Commit | What it did |
| --- | --- | --- |
| Rebrand | `ea9a60b` | M-GEAR identity, upstream naming stripped across code, docs and UI strings. |
| Hypothesis DAG | `871c86a` | `hypotheses` table (migration `0015`), prediction scored at intent termination, refuted claims fed back to the planner, `GET /api/tasks/{id}/hypotheses`. |
| Payload synthesis | `849730b` | `synthesis/` package: deterministic mutation loop with a response oracle (status/length/reflection/timing), shared context store, scope-gated HTTP sender. |
| Operator injection | `5a19b33` | `POST /api/operator/inject` at priority 9, `target_worker` filter in `claimNext`, directive rendered into the worker prompt, joins the hypothesis DAG. |
| Aggressive mode | `b11cfae` | `MGEAR_AGGRESSIVE_MODE`: urgency inside existing scope only, refusals logged and never widened; `POST /api/operator/halt` kill switch with session revocation and `logs/teardown-*.log`. |
| Architecture docs | `ecfed38` | `docs/ARCHITECTURE.md` §7 records all four features and the intentional `bigint` (not `uuid`) key deviation. |
| Operator UI | `6936278` | Three-pane task view (queue+injection / live activity / findings+traffic), Halt button in global and task headers, i18n in en/tr/zh-CN. |
| Identity assets | `9575b51` | Gear→chevron mark in `#1a1a1a` / `#ff5c00` / `#f2efe9`: SVG, PNG 512/128, webp, `icon.png`, multi-size favicon, wordmark, repo-level `assets/`. |
| README | `4a82503` | Brand color, M-gear capabilities section, canonical upstream line. |
| Target quarantine | `bfc502a` | Operator no-go list with TTL enforced at the target gate for every worker; `GET/POST/DELETE /api/operator/quarantine`. |
| Planner steering | `5170730` | `operator_steering` table (migration `0016`), directives rendered into the planner's situational block with a round budget; `GET/POST/DELETE /api/operator/steer`. |
| Auto-synthesis | `5771b2f` | `MGEAR_AUTOSYNTH`: a confirmed finding that names an injectable endpoint enqueues a synthesis intent (deduped, priority 6, joins the DAG). |

### What opencode wrote from scratch

New files it authored (not touched by the rebrand):

```
config/autosynth.go            config/autosynth_test.go
db/autosynth.go                db/steering.go                db/steering_test.go
db/migrations/0016_operator_steering.sql
intercept/quarantine.go        intercept/quarantine_test.go
server/autosynth.go            server/autosynth_test.go
server/steer.go                server/quarantine.go
web/src/components/kill-switch.tsx
web/src/app/(main)/function/tasks/detail/_tabs/operator-tab.tsx
docs/ARCHITECTURE.md (§7)      opencode.md (this file)
```

Generated artifacts (produced by a script, not hand-edited, so vector and raster
cannot drift): `web/public/logo.{svg,png,webp,webp}`, `wordmark.{svg,png}`,
`web/src/app/icon.png`, `favicon.ico`, `assets/m-gear-*`. The generator lives
outside the repo; the SVGs are checked in and are the source of truth for review.

## The agent's design decisions worth knowing

- **`hypotheses` uses `BIGINT` keys, not `uuid`.** The task asked for uuid
  primary/foreign keys; the schema has zero uuid columns and `tasks.id` /
  `exploration_nodes.id` are `BIGSERIAL`, so a uuid FK could not reference them.
  The requested column names and semantics were kept with bigint keys. Recorded
  in the migration comment and `docs/ARCHITECTURE.md` §7.1.
- **Quarantine outranks everything.** It is checked before asset rules and
  before exemptions: an operator placing a host off-limits is a direct decision,
  not a scope rule, so no exemption or pin can route around it, and only the
  operator (or TTL expiry) lifts it.
- **Steering is bounded twice.** A round budget (rendered rounds are consumed,
  rows delete at zero) *and* an optional TTL, so a directive can never silently
  become permanent policy.
- **Aggressive mode never widens scope.** It raises urgency inside the existing
  scope; refusals are logged (`[scope] REFUSED …`) and stay refusals.
- **Auto-synthesis is deduped and off by default.** `MGEAR_AUTOSYNTH` gates it,
  `HasOpenSynthesisIntent` prevents a burst of findings from queueing N loops
  against one endpoint, and the hook runs *after* the planner wake so the extra
  DB reads never delay the finding notification.

## Verification run before each push

```bash
go build ./...          # 0
go vet ./...            # 0
go test ./config ./db ./synthesis ./intercept ./traffic   # ok
cd web && npm ci && npm run build                          # 31 static pages
# i18n: 2787 keys, 0 missing, full tr/zh-CN parity, 0 placeholder mismatches
# secrets: regex scan over tracked files — 0 hits
# identity: grep for upstream product name outside UPSTREAM.txt — 0 hits
md5sum LICENSE         # eb1e647870add0502f8f010b19de32af (identical to upstream)
```

Known-acceptable failures in this container (they also fail on a pristine
upstream checkout, so they are not regressions): the `agent` package's
`*AsRoot` / `/proc/1/environ` isolation tests, and Biome `check` reporting
format/import-order diffs on files this session never touched (Biome is not in
CI or `scripts/verify.sh`).

## Reproducing a phase

```bash
git checkout <phase-commit>^        # state before the phase
# apply the phase's file list from the table above
go build ./... && go vet ./... && go test ./...
git diff                            # review exactly what changed
```

Each phase commit is self-contained: buildable, vetted and tested on its own,
so any of them can be reverted without undoing the others.
