package core

// StateOp is a change to terraform state that is orthogonal to the
// infrastructure action: a resource can be moved *and* updated, or imported
// *and* updated. Forget is both an Action (plan ["forget"]) and a StateOp,
// so `state_op` filters and the "Terraform-only" counts see it.
type StateOp string

const (
	StateOpImport StateOp = "import" // import {} block — object enters state
	StateOpMove   StateOp = "move"   // moved {} block — object re-addressed in state
	StateOpForget StateOp = "forget" // removed {} with destroy = false — object leaves state
)

// StateOpStyle is how plan diagrams draw a resource whose only change is
// this state operation. When the resource also has an infrastructure
// action, the action's style wins and the state op is shown as a badge.
func StateOpStyle(op StateOp) ChangeStyle {
	switch op {
	case StateOpImport:
		return ChangeStyle{Fill: "#e3d7f7", Stroke: "#6a1b9a", Eraser: "purple", Word: "brought under Terraform"}
	case StateOpMove:
		return ChangeStyle{Fill: "#d6e8fb", Stroke: "#1565c0", Eraser: "blue", Word: "renamed in Terraform only, no change in the cloud"}
	case StateOpForget:
		info, _ := LookupAction(ActionForget)
		return info.Style
	}
	return UnchangedStyle
}

// StateOpOrder is the canonical display order.
var StateOpOrder = []StateOp{StateOpImport, StateOpMove, StateOpForget}

// IsMove reports whether a moved {} block re-addresses this resource.
func (rc ResourceChange) IsMove() bool {
	return rc.PreviousAddress != "" && rc.PreviousAddress != rc.Address
}

// IsForget reports whether terraform will drop this object from state
// without destroying it — either a plain ["forget"] or any action list
// carrying a forget step.
func (rc ResourceChange) IsForget() bool {
	if rc.Action == ActionForget {
		return true
	}
	for _, a := range rc.RawActions {
		if a == string(ActionForget) {
			return true
		}
	}
	return false
}

// StateOps returns the state operations on this resource in StateOpOrder.
// A list because move+import on one resource is possible.
func (rc ResourceChange) StateOps() []StateOp {
	var ops []StateOp
	if rc.IsImport {
		ops = append(ops, StateOpImport)
	}
	if rc.IsMove() {
		ops = append(ops, StateOpMove)
	}
	if rc.IsForget() {
		ops = append(ops, StateOpForget)
	}
	return ops
}

// HasStateOp reports whether op is among rc.StateOps().
func (rc ResourceChange) HasStateOp(op StateOp) bool {
	switch op {
	case StateOpImport:
		return rc.IsImport
	case StateOpMove:
		return rc.IsMove()
	case StateOpForget:
		return rc.IsForget()
	}
	return false
}

// IsReportable is the report filter: false only for a plain no-op (nothing
// changes and no state operation). Data-source reads stay reportable.
func (rc ResourceChange) IsReportable() bool {
	return rc.Action != ActionNoOp || len(rc.StateOps()) > 0
}

// IsChange reports whether there is something to approve: an infrastructure
// action (create, update, delete, replace, forget) or any state operation.
// Reads and plain no-ops are not changes.
func (rc ResourceChange) IsChange() bool {
	switch rc.Action {
	case ActionCreate, ActionUpdate, ActionDelete, ActionReplace, ActionForget:
		return true
	}
	return len(rc.StateOps()) > 0
}

// CountStateOps tallies state operations across changes. Returns nil when
// there are none, so callers can treat an empty map as "no state changes".
func CountStateOps(changes []ResourceChange) map[StateOp]int {
	var counts map[StateOp]int
	for i := range changes {
		for _, op := range changes[i].StateOps() {
			if counts == nil {
				counts = make(map[StateOp]int)
			}
			counts[op]++
		}
	}
	return counts
}

// TotalStateOpCounts sums StateOpCounts across groups (nil when none).
func TotalStateOpCounts(groups []ModuleGroup) map[StateOp]int {
	var total map[StateOp]int
	for _, g := range groups {
		for op, n := range g.StateOpCounts {
			if total == nil {
				total = make(map[StateOp]int)
			}
			total[op] += n
		}
	}
	return total
}

// RefreshStateOpCounts recomputes StateOpCounts on every group and on the
// report from the resources. Called after building and after loading a
// report, so the counts never depend on what was serialized.
func RefreshStateOpCounts(r *Report) {
	if r == nil {
		return
	}
	for i := range r.ModuleGroups {
		r.ModuleGroups[i].StateOpCounts = CountStateOps(r.ModuleGroups[i].Changes)
	}
	r.StateOpCounts = TotalStateOpCounts(r.ModuleGroups)
}
