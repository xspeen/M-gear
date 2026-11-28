package db

import (
	"testing"
	"time"
)

// TestSteeringRoundBudget exercises the full 3F lifecycle: add, read back for
// a task (global rows included), consume the round budget down to deletion,
// and clear. Skips when PostgreSQL is unavailable, like every other live-DB
// test in this package.
func TestSteeringRoundBudget(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	exp, err := d.CreateExploration("steering-test", "steering-test goal")
	if err != nil {
		t.Fatal(err)
	}
	task, err := d.CreateTask("steering-test", "steering-test goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	s := d.Exploration(exp)
	defer s.ClearSteering(0, 0)
	taskID := task.ID

	if _, err := s.AddSteering(taskID, "", 3, 0); err != ErrBadSteering {
		t.Errorf("empty directive: err = %v, want ErrBadSteering", err)
	}
	if _, err := s.AddSteering(taskID, "pivot to auth", 0, 0); err != ErrBadSteering {
		t.Errorf("zero rounds: err = %v, want ErrBadSteering", err)
	}

	global, err := s.AddSteering(0, "stay in scope, no prod writes", 3, 0)
	if err != nil {
		t.Fatalf("add global: %v", err)
	}
	local, err := s.AddSteering(taskID, "try the login flow first", 2, time.Hour)
	if err != nil {
		t.Fatalf("add local: %v", err)
	}

	rows, err := s.ActiveSteering(taskID)
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("active = %d rows, want 2 (global + task)", len(rows))
	}
	if rows[0].ID != local.ID || rows[1].ID != global.ID {
		t.Errorf("order = [%d %d], want newest first [%d %d]",
			rows[0].ID, rows[1].ID, local.ID, global.ID)
	}

	// A task with no rows of its own still sees the global directive.
	otherTask, err := d.CreateTask("steering-other", "other goal", nil, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	otherRows, err := s.ActiveSteering(otherTask.ID)
	if err != nil {
		t.Fatalf("active other: %v", err)
	}
	if len(otherRows) != 1 || otherRows[0].ID != global.ID {
		t.Fatalf("other task rows = %+v, want only the global directive", otherRows)
	}

	// Round 1 of 3: still there. Round 2: still there. Round 3: gone.
	s.ConsumeSteeringRound(taskID)
	s.ConsumeSteeringRound(taskID)
	rows, err = s.ActiveSteering(taskID)
	if err != nil {
		t.Fatalf("active after 2 rounds: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("after 2 rounds = %d rows, want 2 (budget 3 and 2)", len(rows))
	}
	s.ConsumeSteeringRound(taskID)
	rows, err = s.ActiveSteering(taskID)
	if err != nil {
		t.Fatalf("active after 3 rounds: %v", err)
	}
	if len(rows) != 1 || rows[0].ID != local.ID {
		t.Fatalf("after 3 rounds = %+v, want only the 2-round task directive", rows)
	}

	// The task-scoped directive expires on its own once its budget is spent.
	s.ConsumeSteeringRound(taskID)
	rows, err = s.ActiveSteering(taskID)
	if err != nil {
		t.Fatalf("active after 4 rounds: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("after 4 rounds = %+v, want everything consumed", rows)
	}
}

// TestSteeringClearAndExpiry covers the two ways a directive ends early: the
// operator clearing it, and its TTL passing.
func TestSteeringClearAndExpiry(t *testing.T) {
	d, err := Open(testDSN(t))
	if err != nil {
		SkipPGUnavailable(t, err)
	}
	defer d.Close()

	exp, err := d.CreateExploration("steering-clear", "steering-clear goal")
	if err != nil {
		t.Fatal(err)
	}
	s := d.Exploration(exp)
	defer s.ClearSteering(0, 0)

	// TTL in the past is accepted on write but never served.
	born, err := s.AddSteering(0, "already stale", 5, time.Nanosecond)
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	time.Sleep(5 * time.Millisecond)
	rows, err := s.ActiveSteering(0)
	if err != nil {
		t.Fatalf("active: %v", err)
	}
	for _, r := range rows {
		if r.ID == born.ID {
			t.Fatal("expired directive must not be served")
		}
	}

	a, err := s.AddSteering(0, "first", 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.AddSteering(0, "second", 5, 0)
	if err != nil {
		t.Fatal(err)
	}
	n, err := s.ClearSteering(0, a.ID)
	if err != nil || n != 1 {
		t.Fatalf("clear by id: n=%d err=%v, want 1", n, err)
	}
	n, err = s.ClearSteering(0, 0)
	if err != nil || n != 1 {
		t.Fatalf("clear all: n=%d err=%v, want 1 (the second row)", n, err)
	}
	rows, err = s.ActiveSteering(0)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows after clear-all = %+v, want none", rows)
	}
	if _, err := s.AddSteering(0, b.Directive, 5, 0); err != nil {
		t.Fatalf("re-add after clear: %v", err)
	}
}
