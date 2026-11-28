-- Operator planner steering (3F): a directive the planner must see on its next
-- rounds, written by the operator straight into the planning prompt without
-- going through the injection channel (which targets workers, not the planner).
--
-- task_id NULL = applies to every task. remaining_rounds decrements once per
-- planning round that renders the directive; at 0 the row is deleted, so a
-- steering note is a bounded instruction and cannot silently become permanent
-- policy. expires_at is a second, independent bound.
CREATE TABLE IF NOT EXISTS operator_steering (
    id                BIGSERIAL PRIMARY KEY,
    task_id           BIGINT REFERENCES tasks(id) ON DELETE CASCADE,
    directive         TEXT NOT NULL,
    remaining_rounds  INT NOT NULL DEFAULT 3 CHECK (remaining_rounds > 0),
    created_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    expires_at        TIMESTAMPTZ
);
CREATE INDEX IF NOT EXISTS idx_operator_steering_task
    ON operator_steering(task_id, id DESC);
