-- Hypothesis DAG (3A): every dispatched intent carries a falsifiable claim.
--
-- Column note: the task spec asked for uuid primary/foreign keys, but this
-- schema uses BIGSERIAL for tasks.id and exploration_nodes.id and has no uuid
-- columns at all; a uuid intent_id could not reference them. The columns below
-- keep the requested names/semantics with the bigint keys the rest of the
-- schema uses. See ARCHITECTURE.md.
CREATE TABLE IF NOT EXISTS hypotheses (
    id            BIGSERIAL PRIMARY KEY,
    task_id       BIGINT NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    intent_id     BIGINT NOT NULL REFERENCES exploration_nodes(id) ON DELETE CASCADE,
    statement     TEXT NOT NULL,
    predicted     TEXT NOT NULL DEFAULT '',
    status        TEXT NOT NULL DEFAULT 'open'
                  CHECK (status IN ('open','confirmed','falsified')),
    evidence_ref  TEXT,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    resolved_at   TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_hypotheses_task_status
    ON hypotheses(task_id, status, resolved_at DESC NULLS LAST);
CREATE INDEX IF NOT EXISTS idx_hypotheses_intent ON hypotheses(intent_id);
