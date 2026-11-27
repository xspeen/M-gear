package db

import "encoding/json"

// Intent payload keys the operator injection channel (3C) adds to an intent.
const (
	PayloadOperatorDirective = "operator_directive"
	PayloadTargetWorker      = "target_worker"
	PayloadWorkerType        = "worker_type"
)

// OperatorDirective returns the natural-language instruction an operator
// injected into this intent, or "" when there is none. It is appended to the
// worker's normal task context (3C.3).
func OperatorDirective(n *Node) string {
	if n == nil || len(n.Payload) == 0 {
		return ""
	}
	var p struct {
		Directive string `json:"operator_directive"`
	}
	if err := json.Unmarshal(n.Payload, &p); err != nil {
		return ""
	}
	return p.Directive
}

// OperatorTargetWorker returns the worker an operator injection is addressed
// to, or "" when any worker may claim it (3C.2).
func OperatorTargetWorker(n *Node) string {
	if n == nil || len(n.Payload) == 0 {
		return ""
	}
	var p struct {
		Target string `json:"target_worker"`
	}
	if err := json.Unmarshal(n.Payload, &p); err != nil {
		return ""
	}
	return p.Target
}
