package scenario

import (
	"fault/ast"
	"fault/util"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"gonum.org/v1/gonum/stat/distuv"
)

type Logger struct {
	Events          []Event
	Uncertains      map[string][]float64
	BranchIndexes   map[string][]int    // function_name : [event_index_1, event_index_2]
	FuncIndexes     map[string][]int    // function_name : [entry_index, exit_index]
	BranchVars      map[string][]string // function_name : [var_name_1, var_name_2]
	ForksCaps       map[string][]string // var_name_phi : [var_name_endstate1, var_name_endstate2]
	Forks           map[string][]string // branch_name : [var_name_1, var_name_2]
	ForkQueue       []*util.StringSet
	Results         map[string]string // var_name : solution value
	StringRules     map[string]string // var_name : string rule
	IsStringRule    map[string]bool
	IsCompound      map[string]bool // Filter display of compound rules
	IsPhi           map[string]bool
	BranchSelectors []*BranchSelector // rules to make the solution easier to parse
	// RoundPhis stores per-variable phi SSA history: index 0 = initial SSA (before any rounds),
	// index N = phi output SSA after round N. Used by HistoryWrap to resolve value[now-N].
	// Only the last phi per round is kept: multiple phi nodes within the same run-step
	// (e.g. from nested guards) collapse to the final value for that step.
	RoundPhis          map[string][]int16
	RoundPhiLastRound  map[string]int // tracks the run-step round of the last entry in RoundPhis
	SystemName         string         // stripped from variable and function names in output
	// CountVars maps display label (e.g. "load instances") to the SSA base name
	// (e.g. "__retries_load_count") for each `multiple`-instantiated flow.
	// Values are read from Results and shown in the Initialize model section.
	CountVars map[string]string
	// Asserts holds the spec's assertion statements with Violated flags already
	// set by EvaluateViolations. Used to filter output to relevant variables.
	// Nil or empty means no assertions — simulation mode, show everything.
	Asserts []*ast.AssertionStatement
	// Assumes holds the spec's assume statements. Used by synthesis rendering
	// to filter output to variables that appear in goal conditions.
	Assumes []*ast.AssertionStatement
}

// NewLogger creates an initialized Logger for tracking solver result interpretation.
func NewLogger() *Logger {
	return &Logger{
		Events:        []Event{},
		Uncertains:    make(map[string][]float64),
		Forks:         make(map[string][]string),
		ForksCaps:     make(map[string][]string),
		Results:       make(map[string]string),
		BranchIndexes: make(map[string][]int),
		BranchVars:    make(map[string][]string),
		FuncIndexes:   make(map[string][]int),
		StringRules:   make(map[string]string),
		IsStringRule:  make(map[string]bool),
		IsCompound:    make(map[string]bool),
		IsPhi:         make(map[string]bool),
		RoundPhis:         make(map[string][]int16),
		RoundPhiLastRound: make(map[string]int),
		CountVars:         make(map[string]string),
	}
}

func (l *Logger) AddRoundPhi(varName string, ssa int16, round int) {
	if lastRound, ok := l.RoundPhiLastRound[varName]; ok && lastRound == round {
		// Same run-step round: overwrite the last entry so only the final phi
		// per round is kept (multiple guard phis within one step collapse).
		phis := l.RoundPhis[varName]
		phis[len(phis)-1] = ssa
		l.RoundPhis[varName] = phis
	} else {
		l.RoundPhis[varName] = append(l.RoundPhis[varName], ssa)
		l.RoundPhiLastRound[varName] = round
	}
}

func (l *Logger) EnterFunction(fname string, round int) {

	roundStr := fmt.Sprintf("%d", round)
	l.Events = append(l.Events, &FunctionCall{
		FunctionName: fname,
		Round:        roundStr,
		Type:         "Entry",
	})
}

func (l *Logger) ExitFunction(fname string, round int) {
	roundStr := fmt.Sprintf("%d", round)
	l.Events = append(l.Events, &FunctionCall{
		FunctionName: fname,
		Round:        roundStr,
		Type:         "Exit",
	})
}

func (l *Logger) UpdateVariable(variable string, omit bool) {
	l.Events = append(l.Events, &VariableUpdate{
		Variable: variable,
		Dead:     omit, //omit initialized values to make model output easier to read
	})
}

func (l *Logger) UpdateSolvable(variable string) {
	l.Events = append(l.Events, &Solvable{
		Variable: variable,
	})
}

func (l *Logger) QueueFork(inits []string) {
	if len(inits) == 0 {
		return
	}

	ut := util.NewStrSet()
	for _, v := range inits {
		ut.Add(v)
	}
	l.ForkQueue = append(l.ForkQueue, ut)
}

func (l *Logger) AddPhiOption(phi string, end string) {
	l.IsPhi[phi] = true

	if _, ok := l.ForksCaps[phi]; !ok {
		l.ForksCaps[phi] = []string{end}
	} else {
		l.ForksCaps[phi] = append(l.ForksCaps[phi], end)
	}
	for i, f := range l.ForkQueue {
		if f.In(end) {
			l.Forks[end] = append([]string{}, l.ForkQueue[i].Values()...)
			break
		}
	}
}

func (l *Logger) AddMessage(text string, round int) {
	roundStr := fmt.Sprintf("%d", round)
	l.Events = append(l.Events, &Message{
		Text:  text,
		Round: roundStr,
	})
}

type Event interface {
	MarkDead()
	IsDead() bool
}

type Message struct {
	// For example: hitting a stay() in the statechart
	Event
	Text  string
	Round string
	Dead  bool
}

func (m *Message) MarkDead() {
	m.Dead = true
}

func (m *Message) IsDead() bool {
	return m.Dead
}

type FunctionCall struct {
	Event
	FunctionName string
	Round        string
	Type         string //Entry or Exit
	Dead         bool
}

func (f *FunctionCall) MarkDead() {
	f.Dead = true
}

func (f *FunctionCall) IsDead() bool {
	return f.Dead
}

type VariableUpdate struct {
	Event
	Round    string
	Scope    string
	Variable string
	Dead     bool //Filters out events not in solution
}

func (v *VariableUpdate) MarkDead() {
	v.Dead = true
}

func (v *VariableUpdate) IsDead() bool {
	return v.Dead
}

type Solvable struct {
	Event
	Round        string
	Scope        string
	Variable     string
	Probability  string
	Type         string //Unknown or uncertain
	Distrubution string //Default to Normal
	Dead         bool   //Filters out events not in solution
}

func (s *Solvable) MarkDead() {
	s.Dead = true
}

func (s *Solvable) IsDead() bool {
	return s.Dead
}

func (s *Solvable) SetProbability(val string, mu float64, sigma float64) {
	if s.Type == "Unknown" {
		return
	}

	v, err := strconv.ParseFloat(val, 64)
	if err != nil {
		panic(fmt.Sprintf("failed to parse '%s' as float64: %v", val, err))
	}

	dist := distuv.Normal{
		Mu:    mu,
		Sigma: sigma,
	}
	s.Probability = fmt.Sprintf("%f", dist.Prob(v))
}

func (s *Solvable) GetProbability() string {
	return s.Probability
}

type Choice struct {
	Event
	Operator string
	Options  []string
	Dead     bool
}

func (c *Choice) MarkDead() {
	c.Dead = true
}

func (c *Choice) IsDead() bool {
	return c.Dead
}

func (l *Logger) Trace() {
	var functions []string
	n := 0

	for i, e := range l.Events {
		switch event := e.(type) {
		case *FunctionCall:
			if event.Type == "Entry" {
				fname := fmt.Sprintf("%s-%d", event.FunctionName, n)
				functions = append(functions, fname)
				l.BranchIndexes[fname] = []int{}
				l.BranchVars[fname] = []string{}
				l.FuncIndexes[fname] = []int{i}
				n++
			}
			if event.Type == "Exit" {
				l.FuncIndexes[functions[len(functions)-1]] = append(l.FuncIndexes[functions[len(functions)-1]], i)
				functions = functions[:len(functions)-1]
			}
		case *VariableUpdate:
			var scope string
			if len(functions) == 0 {
				scope = "__global"
			} else {
				scope = functions[len(functions)-1]
			}

			l.BranchIndexes[scope] = append(l.BranchIndexes[scope], i)
			l.BranchVars[scope] = append(l.BranchVars[scope], event.Variable)
		case *Solvable:
			scope := functions[len(functions)-1]
			l.BranchIndexes[scope] = append(l.BranchIndexes[scope], i)
			l.BranchVars[scope] = append(l.BranchVars[scope], event.Variable)

			if event.Type == "Uncertain" {
				// Set probability distribution
				if u, ok := l.Uncertains[event.Variable]; ok {
					event.SetProbability(event.Probability, u[0], u[1])
				} else {
					panic(fmt.Sprintf("Uncertain variable %s not found in Uncertains map", event.Variable))
				}
			}
		}
	}
}

// latestResult finds the most recent SSA value in Results for a base variable name.
// Results keys have the form base_N; this returns the value for the highest N found.
func (l *Logger) latestResult(base string) string {
	best := -1
	val := ""
	prefix := base + "_"
	for k, v := range l.Results {
		if !strings.HasPrefix(k, prefix) {
			continue
		}
		suffix := k[len(prefix):]
		n := 0
		for _, c := range suffix {
			if c < '0' || c > '9' {
				n = -1
				break
			}
			n = n*10 + int(c-'0')
		}
		if n >= 0 && n > best {
			best = n
			val = v
		}
	}
	return val
}

func (l *Logger) IsLoggable(id string) bool {
	//Do not log intermediate states in compound phrases or phis
	return !l.IsCompound[id] && !l.IsPhi[id]
}

// HasLiveVariableUpdates reports whether the event log contains at least one
// non-dead VariableUpdate that is not an internal variable. Specs with empty
// run blocks have no such events and are expected to produce no variable lines.
func (l *Logger) HasLiveVariableUpdates() bool {
	for _, e := range l.Events {
		if e.IsDead() {
			continue
		}
		if vu, ok := e.(*VariableUpdate); ok {
			if !l.IsInternalVariable(vu.Variable) {
				return true
			}
		}
	}
	return false
}

func (l *Logger) Validate() {
	//Vars are in the event log but not in a branch
	var missing []string
	var found bool
	for _, event := range l.Events {
		switch e := event.(type) {
		case *VariableUpdate:
			for _, b := range l.BranchSelectors {
				if slices.Contains(b.Vars, e.Variable) {
					found = true
					break
				}
			}
			if !found {
				missing = append(missing, e.Variable)
			}
			found = false
		default:
			break
		}
	}
}

// Kill prunes dead branches and functions from the logger based on solver results, keeping only the live execution path.
func (l *Logger) Kill() {
	var dead []string
	for _, branch := range l.BranchSelectors {
		name := branch.Id()
		if l.Results[name] == "false" {
			// Kill all the variables in this branch
			dead = append(dead, branch.Vars...)
		}
	}

	if len(dead) == 0 {
		return
	}

	// First pass: mark dead variables
	for i, event := range l.Events {
		switch e := event.(type) {
		case *VariableUpdate:
			if slices.Contains(dead, e.Variable) {
				l.Events[i].MarkDead()
			}
		case *Solvable:
			if slices.Contains(dead, e.Variable) {
				l.Events[i].MarkDead()
			}
		}
	}

	// Second pass: mark functions dead if they have no live variable updates
	for fname, indices := range l.FuncIndexes {
		if len(indices) < 1 {
			continue
		}

		// Synthesis slot functions (synth_N) are always kept alive — Print() handles
		// their display via synthChoice, regardless of what their nested candidates do.
		funcBaseName := strings.TrimRight(fname, "0123456789")
		funcBaseName = strings.TrimSuffix(funcBaseName, "-")
		if isSynthSlotName(funcBaseName) {
			continue
		}

		entryIdx := indices[0]
		var exitIdx int
		if len(indices) >= 2 {
			exitIdx = indices[1]
		} else {
			// No exit event, use end of events list
			exitIdx = len(l.Events)
		}

		// Check if this function has any direct variable updates (not in nested functions)
		// Use BranchIndexes which tracks events directly in this function's scope
		hasLiveUpdates := false
		if varIndices, ok := l.BranchIndexes[fname]; ok {
			for _, idx := range varIndices {
				if l.Events[idx].IsDead() {
					continue
				}
				switch e := l.Events[idx].(type) {
				case *VariableUpdate:
					if !l.IsInternalVariable(e.Variable) {
						hasLiveUpdates = true
						break
					}
				case *Solvable:
					if !l.IsInternalVariable(e.Variable) {
						hasLiveUpdates = true
						break
					}
				}
			}
		}

		// Also check for messages or alive nested function calls directly in this function
		if !hasLiveUpdates {
			for i := entryIdx + 1; i < exitIdx; i++ {
				if l.Events[i].IsDead() {
					continue
				}
				if _, ok := l.Events[i].(*Message); ok {
					hasLiveUpdates = true
					break
				}
				if fc, ok := l.Events[i].(*FunctionCall); ok && fc.Type == "Entry" {
					hasLiveUpdates = true
					break
				}
			}
		}

		// If no live updates (only nested functions), mark the function entry (and exit if exists) as dead
		if !hasLiveUpdates {
			l.Events[entryIdx].MarkDead()
			if len(indices) >= 2 {
				l.Events[exitIdx].MarkDead()
			}
		}
	}
}

type BranchSelector struct {
	Name string
	SSA  int
	Cond []string
	Vars []string // all the vars in this branch
}

func (bs *BranchSelector) Id() string {
	return fmt.Sprintf("%s_%d", bs.Name, bs.SSA)
}

func (bs *BranchSelector) WriteRule() string {
	name := bs.Id()
	if len(bs.Cond) == 0 {
		// No phi conditions (e.g. unfunc stubs with empty bodies).
		// Selector is a free Bool constrained only by the exactly-one assertion.
		return ""
	}

	if len(bs.Cond) == 1 {
		return fmt.Sprintf("(= %s %s)", name, bs.Cond[0])
	}
	return fmt.Sprintf("(= %s (and %s))", name, strings.Join(bs.Cond, "\n"))
}

func (bs *BranchSelector) String() string {
	return fmt.Sprintf("branch_selector %s_%d", bs.Name, bs.SSA)
}

func (l *Logger) NewBranchSelector(name string, ssa int, cond []string, inits []string) *BranchSelector {
	return &BranchSelector{
		Name: name,
		SSA:  ssa,
		Cond: cond,
		Vars: inits,
	}
}

func (l *Logger) AddBranchSelector(s *BranchSelector) {
	l.BranchSelectors = append(l.BranchSelectors, s)
}

// stripSysPrefix removes the system name prefix (e.g. "waterpumpmonitor_") from a
// variable or function name so output is readable without the model-level namespace.
func (l *Logger) stripSysPrefix(name string) string {
	if l.SystemName == "" {
		return name
	}
	prefix := l.SystemName + "_"
	if strings.HasPrefix(name, prefix) {
		return name[len(prefix):]
	}
	return name
}

// displayFuncName strips the LLVM basic block suffix (e.g. "-%8") from a function name.
func displayFuncName(fname string) string {
	if i := strings.LastIndex(fname, "-%"); i >= 0 {
		if suffix := fname[i+2:]; len(suffix) > 0 {
			allDigits := true
			for _, c := range suffix {
				if c < '0' || c > '9' {
					allDigits = false
					break
				}
			}
			if allDigits {
				return fname[:i]
			}
		}
	}
	return fname
}

// roundValue returns the solver-assigned value for varBase at the boundary of the
// given round using RoundPhis. round 0 = initial (before any steps); round N = after
// step N. Returns ("", false) if no RoundPhi data is available for this variable/round.
func (l *Logger) roundValue(varBase string, round int) (string, bool) {
	phis, ok := l.RoundPhis[varBase]
	if !ok || round < 0 || round >= len(phis) {
		return "", false
	}
	ssaKey := fmt.Sprintf("%s_%d", varBase, int(phis[round]))
	val, ok := l.Results[ssaKey]
	return val, ok
}

// isSynthSlotName returns true if name is a synthesis slot identifier like "synth_1".
func isSynthSlotName(name string) bool {
	if !strings.HasPrefix(name, "synth_") {
		return false
	}
	suffix := name[len("synth_"):]
	for _, c := range suffix {
		if c < '0' || c > '9' {
			return false
		}
	}
	return len(suffix) > 0
}

func getBase(s string) string {
	// Remove the SSA number from the variable name
	parts := strings.Split(s, "_")
	return strings.Join(parts[:len(parts)-1], "_")
}

func (l *Logger) IsNegated(s string) (string, bool) {
	// Check if the string contains "not"
	if strings.Contains(s, "_neg") {
		parts := strings.Split(s, "_neg")
		if len(parts) > 1 {
			return parts[0], true
		}
		panic(fmt.Sprintf("malformed '%s' negated string", s))
	}
	return s, false
}

func (l *Logger) IsInternalVariable(varName string) bool {
	// Filter out internal solver variables:
	// - block selectors: block*true_*, block*false_*
	// - state selectors: *__state-%*
	// - synthesis selectors: synth_N_*
	base := getBase(varName)

	if strings.HasPrefix(base, "block") && (strings.HasSuffix(base, "true") || strings.HasSuffix(base, "false")) {
		return true
	}

	if strings.Contains(base, "__state-%") {
		return true
	}

	if strings.HasPrefix(base, "synth_") {
		return true
	}

	return false
}

// synthChoice finds which candidate function was chosen for a synthesis slot.
// slotName is "synth_N"; returns the function name if a true selector is found.
func (l *Logger) synthChoice(slotName string) string {
	prefix := slotName + "_"
	for varWithSSA, val := range l.Results {
		if val != "true" {
			continue
		}
		base := getBase(varWithSSA)
		if strings.HasPrefix(base, prefix) {
			return strings.TrimPrefix(base, prefix)
		}
	}
	return ""
}

func (l *Logger) Print() {
	fmt.Print(l.String())
}


func (l *Logger) PrintRaw() {
	identLevel := ""
	for _, e := range l.Events {
		switch event := e.(type) {
		case *FunctionCall:
			continue
		case *VariableUpdate:
			// Skip internal solver variables even in raw output
			if l.IsInternalVariable(event.Variable) {
				continue
			}
			fmt.Printf("%s = %s", event.Variable, l.Results[event.Variable])
			if event.Dead {
				fmt.Printf(" is dead")
			}
			fmt.Printf("\n")
		case *Solvable:
			// Skip internal solver variables even in raw output
			if l.IsInternalVariable(event.Variable) {
				continue
			}
			fmt.Printf("%s = %s", event.Variable, l.Results[event.Variable])
			if event.Dead {
				fmt.Printf(" is dead")
			}
			fmt.Printf("\n")
		case *Message:
			fmt.Printf("%s%s\n", identLevel, event.Text)
		}
	}
	fmt.Print("\n")
}

// relevantVars builds a set of base variable names from a slice of assertions.
// When violated-only is true, only violated assertions contribute.
// Returns nil when stmts is empty — callers treat nil as "show everything"
// (simulation mode: no asserts means no filtering).
func relevantVars(stmts []*ast.AssertionStatement, violatedOnly bool) map[string]bool {
	if len(stmts) == 0 {
		return nil
	}
	out := make(map[string]bool)
	for _, a := range stmts {
		if violatedOnly && !a.Violated {
			continue
		}
		for _, av := range ast.CollectAssertVars(a.Constraint.Left) {
			for _, inst := range av.Instances {
				// AssertVar instances are already base names (no SSA suffix).
				out[inst] = true
			}
		}
		for _, av := range ast.CollectAssertVars(a.Constraint.Right) {
			for _, inst := range av.Instances {
				out[inst] = true
			}
		}
	}
	return out
}

// specKind classifies the spec type based on the event log.
type specKind int

const (
	specKindBooleanLogic specKind = iota // empty run block — no step functions
	specKindTemporal                     // has steps, no synthesis slots
	specKindSynthesis                    // has steps with synth_* synthesis slots
)

func (l *Logger) specKind() specKind {
	hasSteps := false
	hasSynth := false
	for _, e := range l.Events {
		// Do NOT skip dead events: Kill() marks parallel-branch losers dead, but
		// their presence still indicates the spec has steps. A bathtub spec with
		// all function calls killed still has FunctionCall events in the log and
		// must route to temporal, not boolean logic.
		fc, ok := e.(*FunctionCall)
		if !ok {
			continue
		}
		if fc.FunctionName != "@__run" {
			hasSteps = true
			if strings.HasPrefix(fc.FunctionName, "synth_") {
				hasSynth = true
			}
		}
	}
	if !hasSteps {
		return specKindBooleanLogic
	}
	if hasSynth {
		return specKindSynthesis
	}
	return specKindTemporal
}

// String returns the formatted output as a string instead of printing.
// It dispatches to a type-specific renderer based on the spec kind.
func (l *Logger) String() string {
	switch l.specKind() {
	case specKindBooleanLogic:
		return l.stringBooleanLogic()
	case specKindSynthesis:
		return l.stringSynthesis()
	default:
		return l.stringTemporal()
	}
}

// stringBooleanLogic renders results for specs with an empty run block.
// There is no step trace — the entire output is the Initialize model section
// showing string-rule values resolved by the solver. No currentState tracking
// or pre-seeding is needed because there are no transitions to narrate.
// When l.Asserts is non-empty, only rules feeding into violated asserts are shown.
// When l.Asserts is empty (simulation mode) all rules are shown.
func (l *Logger) stringBooleanLogic() string {
	filter := relevantVars(l.Asserts, true)

	var root strings.Builder

	root.WriteString("\nInitialize model\n")
	root.WriteString("-----------------------------------\n")

	for label, base := range l.CountVars {
		if val, ok := l.Results[base+"_0"]; ok {
			display := val
			if strings.HasSuffix(display, ".0") {
				display = display[:len(display)-2]
			}
			root.WriteString(fmt.Sprintf("   %s: %s\n", label, display))
		}
	}

	for base, label := range l.StringRules {
		// Skip variables not referenced in violated asserts (when filter is active).
		if filter != nil && !filter[base] {
			continue
		}
		val := l.latestResult(base)
		if val == "" {
			continue
		}
		display := strings.ToUpper(val)
		root.WriteString(fmt.Sprintf("   %s is %s\n", label, display))
	}

	root.WriteString("\n")
	return root.String()
}

// stringTemporal renders results for specs with step functions and no synthesis
// slots. It shows a full step trace filtered to variables in violated asserts.
// When l.Asserts is empty (simulation mode) all variables are shown.
func (l *Logger) stringTemporal() string {
	filter := relevantVars(l.Asserts, true)
	return l.renderSteps(filter)
}

// stringSynthesis renders results for specs containing synthesis slots (__).
// It narrates the solver's chosen operation sequence, filtered to variables
// referenced in assumes (the goal conditions).
// When l.Assumes is empty all variables are shown.
// When any assertion is violated, filter to violated assert variables only —
// same as temporal counterexample mode. The assumes are search constraints
// in that case, not goals, so they are not the story.
func (l *Logger) stringSynthesis() string {
	for _, a := range l.Asserts {
		if a.Violated {
			return l.renderSteps(relevantVars(l.Asserts, true))
		}
	}
	filter := relevantVars(l.Assumes, false)
	return l.renderSteps(filter)
}

// renderSteps is the shared step-trace renderer used by stringTemporal and
// stringSynthesis. filter is a set of base variable names to display; nil means
// show everything (simulation mode). It handles the full event loop including
// synth_* narration (which fires only when synthesis events are present),
// __state hoisting, and the currentState pre-seed for true-initialized boolean stocks.
//
// Each open function is buffered; on exit the buffer is only flushed to the
// parent if it contains at least one line. This means functions with no
// observable variable changes are silently omitted.
func (l *Logger) renderSteps(filter map[string]bool) string {
	type frame struct {
		displayName  string
		originalName string // function name before stripping system prefix (no @ prefix)
		round        string
		buf          strings.Builder
	}

	var stack []*frame

	// currentRound tracks the current execution round, updated from function call
	// entry events. Used by roundValue() to get clean phi-output values instead of
	// raw SSA values for variables that have RoundPhis entries.
	currentRound := 0
	// writtenInRound deduplicates variable transitions within a single round,
	// preventing toggle artifacts from multiple SSA updates per variable.
	writtenInRound := make(map[string]bool)
	var root strings.Builder

	// initialStates collects "Set variable X to value true" lines for state
	// variables active at model start. Printed as a block before the "---" divider.
	var initialStates []string

	// write sends s to the innermost open frame, or to root when no frame is open.
	write := func(s string) {
		if len(stack) > 0 {
			stack[len(stack)-1].buf.WriteString(s)
		} else {
			root.WriteString(s)
		}
	}

	// indent returns whitespace appropriate for the current nesting depth.
	// len(stack)==0 means we are at the @__run body level (1 level of indent).
	indent := func() string {
		return strings.Repeat("   ", len(stack)+1)
	}

	// flush pops the topmost frame. If its buffer is non-empty the function
	// header and body are written to the new top (or root). Empty frames are
	// dropped — this is what hides functions with no observable events.
	flush := func() {
		if len(stack) == 0 {
			return
		}
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		content := f.buf.String()
		if content == "" {
			return
		}
		ind := strings.Repeat("   ", len(stack)+1)

		// For __state functions, suppress the output entirely when the corresponding
		// state variable was false at the start of this round. This prevents frame
		// condition artifacts from dead-state SSA paths from appearing as spurious
		// function executions after the state has been left via leave().
		if strings.HasSuffix(f.displayName, "__state") && f.originalName != "" && f.round != "" {
			stateBase := strings.TrimSuffix(f.originalName, "__state")
			roundNum, err := strconv.Atoi(f.round)
			if err == nil {
				checkRound := roundNum - 1
				if phiVersions, ok := l.RoundPhis[stateBase]; ok && checkRound >= 0 && checkRound < len(phiVersions) {
					ssaIdx := phiVersions[checkRound]
					ssaKey := fmt.Sprintf("%s_%d", stateBase, int(ssaIdx))
					if l.Results[ssaKey] == "false" {
						return
					}
				}
			}
		}

		// For state functions (Foo__state), if the first buffered line sets the
		// corresponding state variable to true, hoist it before the function header.
		// This makes clear that the state was activated before the function ran,
		// not that the function activated itself.
		if strings.HasSuffix(f.displayName, "__state") {
			stateName := strings.TrimSuffix(f.displayName, "__state")
			innerInd := ind + "   "
			marker := fmt.Sprintf("%sSet variable %s to value true\n", innerInd, stateName)
			if strings.HasPrefix(content, marker) {
				// Collect into the initial-state block rather than writing inline.
				initialStates = append(initialStates, fmt.Sprintf("%sSet variable %s to value true\n", ind, stateName))
				content = content[len(marker):]
			}
		}

		write(fmt.Sprintf("%sRun function %s\n", ind, f.displayName))
		if content != "" {
			write(content)
		}
	}

	// currentState: base variable name → latest known value.
	currentState := make(map[string]string)

	// Pre-scan the event log to seed currentState from run-block direct
	// assignments only. This avoids picking up SSA helper variables that
	// happen to share the same _1 index as real initial states.
	{
		inRun, depth := false, 0
		for _, e := range l.Events {
			switch ev := e.(type) {
			case *FunctionCall:
				if ev.FunctionName == "@__run" {
					if ev.Type == "Entry" {
						inRun = true
					} else {
						inRun = false
					}
				} else if inRun {
					if ev.Type == "Entry" {
						depth++
					} else {
						depth--
					}
				}
			case *VariableUpdate:
				if inRun && depth == 0 && !e.IsDead() && !l.IsInternalVariable(ev.Variable) {
					if val := l.Results[ev.Variable]; val == "true" {
						currentState[getBase(ev.Variable)] = val
					}
				}
			}
		}
		// Also seed currentState from the _0 SSA solver result for each variable whose
		// declared initial stock value is "true". This enables "old → new" transition
		// display when a stock boolean is initialized true and then changes to false.
		// Only seed "true" values: seeding "false" would change "Set variable X to true"
		// output into "false → true" format, breaking statechart __state hoisting.
		// Do NOT seed string-rule variables: they are boolean propositions whose
		// initial value is already shown in the Initialize model header via latestResult().
		// Pre-seeding them causes the step-trace display guard (hasOldValue && oldValue==newValue)
		// to silently suppress first appearances when the rule stays true — issue #80.
		for varSSA, val := range l.Results {
			if val != "true" || !strings.HasSuffix(varSSA, "_0") {
				continue
			}
			base := varSSA[:len(varSSA)-2]
			if !l.IsInternalVariable(varSSA) && l.IsLoggable(base) && !l.IsStringRule[base] {
				if _, already := currentState[base]; !already {
					currentState[base] = "true"
				}
			}
		}
	}

	// Seed initial true states from RoundPhi round-0 values. This covers state
	// variables whose initial value is tracked via phi nodes rather than direct
	// SSA assignments visible in the pre-seed loop. Without this, variables that
	// start true (e.g. service_idle before the first round) would be missing from
	// the Initialize section and from oldValue comparison in round 1.
	for varBase, phis := range l.RoundPhis {
		if len(phis) == 0 {
			continue
		}
		if filter != nil && !filter[varBase] {
			continue
		}
		if _, already := currentState[varBase]; already {
			continue
		}
		ssaKey := fmt.Sprintf("%s_%d", varBase, int(phis[0]))
		if l.Results[ssaKey] == "true" && !l.IsStringRule[varBase] {
			currentState[varBase] = "true"
			initialStates = append(initialStates, fmt.Sprintf("   Set variable %s to value true\n", l.stripSysPrefix(varBase)))
		}
	}

	// componentPrefix returns everything but the last underscore-segment of
	// varName, used to group state variables by component.
	componentPrefix := func(varName string) string {
		parts := strings.Split(varName, "_")
		if len(parts) >= 3 {
			return strings.Join(parts[:len(parts)-1], "_")
		}
		return ""
	}

	// complementaryStates returns base variable names in the same component
	// that are currently true (they will be set to false by the new true state).
	complementaryStates := func(varName string) []string {
		prefix := componentPrefix(varName)
		if prefix == "" {
			return nil
		}
		var out []string
		for other, val := range currentState {
			if val == "true" && other != varName && strings.HasPrefix(other, prefix+"_") {
				out = append(out, other)
			}
		}
		return out
	}

	for _, e := range l.Events {
		if e.IsDead() {
			continue
		}
		switch event := e.(type) {
		case *FunctionCall:
			displayName := displayFuncName(l.stripSysPrefix(event.FunctionName))

			if event.FunctionName == "@__run" {
				if event.Type == "Entry" {
					root.WriteString("\nInitialize model\n")
					root.WriteString("-----------------------------------\n")
					// Show solver-selected instance counts for `multiple` flows.
					for label, base := range l.CountVars {
						if val, ok := l.Results[base+"_0"]; ok {
							// Format as integer: strip trailing ".0" from Real-encoded ints.
							display := val
							if strings.HasSuffix(display, ".0") {
								display = display[:len(display)-2]
							}
							root.WriteString(fmt.Sprintf("   %s: %s\n", label, display))
						}
					}
					// Show string-rule (docstring) variable values.
					// Keys in StringRules are base variable names; Results keys have a _N SSA suffix.
					for base, label := range l.StringRules {
						// Find the most recent SSA value in Results.
						val := l.latestResult(base)
						if val == "" {
							continue
						}
						display := strings.ToUpper(val)
						root.WriteString(fmt.Sprintf("   %s is %s\n", label, display))
					}
					root.WriteString("\nStart model\n")
					root.WriteString("-----------------------------------\n")
				}
				// @__run exit: nothing to flush — content was written directly to root
				continue
			}

			if strings.HasPrefix(event.FunctionName, "synth_") {
				if isSynthSlotName(event.FunctionName) {
					// This is a synthesis slot (e.g. synth_1) — show the choice narration.
					if event.Type == "Entry" {
						if r, err := strconv.Atoi(event.Round); err == nil && r != currentRound {
							currentRound = r
							writtenInRound = make(map[string]bool)
						}
						chosen := l.synthChoice(event.FunctionName)
						if chosen != "" {
							write(fmt.Sprintf("%sFault chose %s (step %s)\n", indent(), chosen, event.Round))
						} else {
							write(fmt.Sprintf("%sSynthesis step %s (unsatisfiable)\n", indent(), event.Round))
						}
						stack = append(stack, &frame{displayName: displayName})
					} else {
						flush()
					}
				}
				// Synthesis candidates (e.g. synth_1_fill) are transparent — their
				// variable updates write directly to the enclosing slot's frame.
				continue
			}

			// Internal block scopes (-%N suffix) are transparent: skip them.
			if displayFuncName(event.FunctionName) != event.FunctionName {
				continue
			}

			if event.Type == "Entry" {
				// Update currentRound from any regular function entry. This covers
				// direct-call rounds (e.g. service.idle in round 1) in addition to
				// synthesis slots, so roundValue() works for all rounds.
				if r, err := strconv.Atoi(event.Round); err == nil && r > 0 && r != currentRound {
					currentRound = r
					writtenInRound = make(map[string]bool)
				}
				orig := event.FunctionName
				if strings.HasPrefix(orig, "@") {
					orig = orig[1:]
				}
				stack = append(stack, &frame{
					displayName:  displayName,
					originalName: orig,
					round:        event.Round,
				})
			} else {
				flush()
			}

		case *VariableUpdate:
			if l.IsInternalVariable(event.Variable) {
				continue
			}
			v := getBase(event.Variable)
			// Apply filter: when filter is non-nil (assert/assume filtering active),
			// skip variables not referenced in the relevant assertions.
			// currentState is still updated below to keep transition tracking correct.
			if filter != nil && !filter[v] {
				currentState[v] = l.Results[event.Variable]
				continue
			}

			// Use round-level diff (RoundPhis) whenever available. This eliminates
			// toggle artifacts from frame conditions and SSA fan-out within a round,
			// and correctly shows transitions in both direct-call and synthesis rounds.
			var newValue, oldValue string
			var hasOldValue bool
			if nv, ok := l.roundValue(v, currentRound); ok {
				newValue = nv
				if ov, ok := l.roundValue(v, currentRound-1); ok {
					// Only treat round-N-1 as a known old value if we have already
					// seen this variable in the trace (currentState is set). If this
					// is the variable's first appearance, treat it as an initial
					// value so the "Set variable X to value Y" path fires correctly.
					if _, seen := currentState[v]; seen {
						oldValue, hasOldValue = ov, true
					}
				} else {
					oldValue, hasOldValue = currentState[v]
				}
				// Deduplicate: if we already wrote this variable for this round,
				// skip display (but still update currentState below).
				if writtenInRound[v] {
					currentState[v] = newValue
					continue
				}
				writtenInRound[v] = true
			} else {
				// No RoundPhi for this variable — fall back to SSA-level values.
				newValue = l.Results[event.Variable]
				oldValue, hasOldValue = currentState[v]
			}

			s, negated := l.IsNegated(v)

			// When a state becomes true, emit implicit false transitions for
			// other states in the same component that were previously true.
			if newValue == "true" && newValue != oldValue {
				for _, comp := range complementaryStates(v) {
					write(fmt.Sprintf("%s%s: true → false\n", indent(), l.stripSysPrefix(comp)))
					currentState[comp] = "false"
				}
			}
			currentState[v] = newValue

			displayV := l.stripSysPrefix(v)
			if l.IsStringRule[s] {
				s = l.StringRules[s]
				if hasOldValue && oldValue != newValue {
					if negated {
						write(fmt.Sprintf("%s not %s: %s → %s\n", indent(), s, strings.ToUpper(oldValue), strings.ToUpper(newValue)))
					} else {
						write(fmt.Sprintf("%s %s: %s → %s\n", indent(), s, strings.ToUpper(oldValue), strings.ToUpper(newValue)))
					}
				} else if !hasOldValue {
					if negated {
						write(fmt.Sprintf("%s not %s is %s\n", indent(), s, strings.ToUpper(newValue)))
					} else {
						write(fmt.Sprintf("%s %s is %s\n", indent(), s, strings.ToUpper(newValue)))
					}
				}
			} else {
				if !hasOldValue && newValue != "false" {
					// Suppress first-time false: a variable being false for the
					// first time is not an observable event in the trace.
					write(fmt.Sprintf("%sSet variable %s to value %s\n", indent(), displayV, newValue))
				} else if hasOldValue && oldValue != newValue {
					write(fmt.Sprintf("%s%s: %s → %s\n", indent(), displayV, oldValue, newValue))
				}
			}

			// When a state leaves (true → false), show sibling states in the same
			// component that became active in this round. This tells the user WHERE
			// the state machine transitioned to, not just that it left.
			// Use roundValue for the pre-round check to avoid currentState corruption
			// from filter-skip events that may have set intermediate SSA values.
			// Emitted regardless of filter — destination is structurally essential.
			if hasOldValue && oldValue == "true" && newValue == "false" {
				prefix := componentPrefix(v)
				if prefix != "" {
					for sibling, phis := range l.RoundPhis {
						if sibling == v || !strings.HasPrefix(sibling, prefix+"_") || len(phis) == 0 {
							continue
						}
						sibNew, ok := l.roundValue(sibling, currentRound)
						if !ok || sibNew != "true" {
							continue
						}
						// Use roundValue for pre-round state to avoid filter-skip corruption.
						prevSibVal, _ := l.roundValue(sibling, currentRound-1)
						if prevSibVal == "true" {
							continue // was already active before this round
						}
						write(fmt.Sprintf("%sSet variable %s to value true\n", indent(), l.stripSysPrefix(sibling)))
						currentState[sibling] = "true"
						writtenInRound[sibling] = true
					}
				}
			}

		case *Solvable:
			if l.IsInternalVariable(event.Variable) {
				continue
			}
			v := getBase(event.Variable)
			newValue := l.Results[event.Variable]
			if event.Type == "Uncertain" {
				write(fmt.Sprintf("%sResolving variable %s to value %s (%s)\n", indent(), l.stripSysPrefix(v), newValue, event.Probability))
			} else {
				write(fmt.Sprintf("%sResolving variable %s to value %s\n", indent(), l.stripSysPrefix(v), newValue))
			}
			currentState[v] = newValue

		case *Message:
			// Messages are encoding artifacts (e.g. "Stay in current state").
			// They are not meaningful model events and are suppressed.
		}
	}

	// Insert the collected initial states
	if len(initialStates) > 0 {
		const model_run = "\nStart model\n-----------------------------------\n"
		const model_init = "\nInitialize model\n-----------------------------------\n"
		s := root.String()
		if idx := strings.Index(s, model_init+model_run); idx >= 0 {
			insertAt := idx + len(model_init)
			root.Reset()
			root.WriteString(s[:insertAt])
			for _, line := range initialStates {
				root.WriteString(line)
			}
			root.WriteString(s[insertAt:])
		}
	}

	root.WriteString("\n")
	return root.String()
}
