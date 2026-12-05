package preprocess

import (
	"fault/ast"
	"fault/listener"
	"fault/util"
	"fmt"
	"strings"

	deepcopy "github.com/barkimedes/go-deepcopy"
)

// Warning is a non-fatal diagnostic emitted during compilation.
// Location is the source position; Message is the human-readable description
// without any severity prefix, so callers can format or filter freely.
type Warning struct {
	Location string
	Message  string
}

func (w Warning) String() string {
	return fmt.Sprintf("warning: %s %s", w.Location, w.Message)
}

type Processor struct {
	Specs                map[string]*SpecRecord
	scope                string
	localIdents          map[string][]string
	trail                util.ImportTrail
	structTypes          map[string]map[string]string
	Processed            *ast.Spec
	initialPass          bool
	inFunc               bool
	inStruct             string
	inState              string
	inGlobal             bool
	inAssert             bool
	StructsPropertyOrder map[string][]string
	Instances            map[string]*ast.StructInstance
	lintMode             bool
	errs                 []error
	warnings             []Warning
}

// Errors returns all collected errors from a lint-mode run.
func (p *Processor) Errors() []error {
	return p.errs
}

// GetWarnings returns all warnings emitted during preprocessing.
func (p *Processor) GetWarnings() []Warning {
	return p.warnings
}

// warn records a non-fatal diagnostic. Warnings are always collected regardless
// of lint mode; they do not stop compilation.
func (p *Processor) warn(location, msg string) {
	p.warnings = append(p.warnings, Warning{Location: location, Message: msg})
}

// collect records a recoverable error in lint mode, or returns it for
// immediate propagation in normal mode.
func (p *Processor) collect(err error) error {
	if err == nil {
		return nil
	}
	if p.lintMode {
		p.errs = append(p.errs, err)
		return nil
	}
	return err
}

func NewProcesser() *Processor {
	return &Processor{
		Specs:                make(map[string]*SpecRecord),
		structTypes:          make(map[string]map[string]string),
		localIdents:          make(map[string][]string),
		initialPass:          true,
		inFunc:               false,
		inGlobal:             false,
		StructsPropertyOrder: make(map[string][]string),
		Instances:            make(map[string]*ast.StructInstance),
	}
}

// Execute runs the preprocessor on a parsed AST, returning a Processor with all spec records populated.
func Execute(l *listener.FaultListener) (pre *Processor, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	pre = NewProcesser()
	pre.StructsPropertyOrder = l.StructsPropertyOrder
	pre.Run(l.AST)
	return pre, nil
}

// ExecuteLint runs the preprocessor in lint mode, collecting recoverable
// errors rather than stopping at the first one.
func ExecuteLint(l *listener.FaultListener) (pre *Processor, err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("%v", r)
		}
	}()
	pre = NewProcesser()
	pre.lintMode = true
	pre.StructsPropertyOrder = l.StructsPropertyOrder
	pre.Run(l.AST)
	return pre, nil
}

// Run walks the AST spec and applies all preprocessing transformations, returning the transformed AST.
func (p *Processor) Run(n *ast.Spec) *ast.Spec {
	tree, err := p.walk(n)
	if err != nil {
		if p.collect(fmt.Errorf("%s %s", err, n.GetToken().Location())) != nil {
			panic(fmt.Sprintf("%s %s", err, n.GetToken().Location()))
		}
	}
	p.initialPass = false

	tree, err = p.walk(tree)
	if err != nil {
		spec := tree.(*ast.Spec)
		if p.collect(fmt.Errorf("%s %s", err, spec.GetToken().Location())) != nil {
			panic(fmt.Sprintf("%s %s", err, spec.GetToken().Location()))
		}
	}
	spec := tree.(*ast.Spec)
	p.dedupeAnnotations(spec)
	p.Processed = spec
	return spec
}

// annotationTargetKey returns a stable, spec-qualified key for an annotation
// target, safe for use as a map key. Identifier.String() drops Spec, so we
// must qualify it explicitly.
func annotationTargetKey(target ast.Expression) string {
	switch t := target.(type) {
	case *ast.Identifier:
		if t.Spec != "" {
			return t.Spec + "." + t.Value
		}
		return t.Value
	case *ast.ParameterCall:
		return strings.Join(t.Value, ".")
	}
	return target.String()
}

// dedupeAnnotations removes duplicate ::inconsistent declarations for the same
// target, keeping the last declaration and emitting a warning for each earlier one.
func (p *Processor) dedupeAnnotations(spec *ast.Spec) {
	// Map target string → index of the first (earliest) occurrence.
	firstIdx := make(map[string]int)
	toRemove := make(map[int]bool)

	for i, stmt := range spec.Statements {
		ann, ok := stmt.(*ast.AnnotationStatement)
		if !ok {
			continue
		}
		key := annotationTargetKey(ann.Target)
		if prev, seen := firstIdx[key]; seen {
			// Earlier occurrence loses; warn and mark it for removal.
			p.warn(ann.Token.Location(),
				fmt.Sprintf("annotation target %q redeclared; the later declaration takes precedence", key))
			toRemove[prev] = true
			firstIdx[key] = i
		} else {
			firstIdx[key] = i
		}
	}

	if len(toRemove) == 0 {
		return
	}

	kept := spec.Statements[:0]
	for i, stmt := range spec.Statements {
		if !toRemove[i] {
			kept = append(kept, stmt)
		}
	}
	spec.Statements = kept
}

func (p *Processor) Partial(spec string, node ast.Node) (ast.Node, error) {
	p.initialPass = true
	p.trail = p.trail.PushSpec(spec)
	return p.walk(node)
}

func (p *Processor) buildIdContext(spec string) []string {
	if p.inState != "" {
		return []string{spec}
	}
	scopeParts := strings.Split(p.scope, "_")
	if scopeParts[0] == "" {
		return []string{spec}
	}
	return append([]string{spec}, scopeParts...)
}

func (p *Processor) namePairs(pairs map[*ast.Identifier]ast.Expression) (map[*ast.Identifier]ast.Expression, []string) {
	var keys []string
	named := make(map[*ast.Identifier]ast.Expression)
	for k, prs := range pairs {
		keys = append(keys, k.String())
		pn := p.buildIdContext(p.trail.CurrentSpec())
		rawid := append(pn, k.String())
		prs.(ast.Nameable).SetId(rawid)
		k.SetId(rawid)
		named[k] = prs
	}
	return named, keys
}

func (p *Processor) collapsibleIf(n ast.Node) bool {
	//Replace nested ifs with if A && B construction
	// checks that the block has only one statement
	// and that statement is another conditional
	switch b := n.(type) {
	case *ast.BlockStatement:
		if len(b.Statements) != 1 {
			return false
		}
		line, ok := b.Statements[0].(*ast.ExpressionStatement)
		if !ok {
			return false
		}
		if _, ok := line.Expression.(*ast.IfExpression); ok {
			return true
		}
		return false
	case *ast.IfExpression:
		if len(b.Consequence.Statements) != 1 {
			return false
		}

		line, ok := b.Consequence.Statements[0].(*ast.ExpressionStatement)
		if !ok {
			return false
		}
		if _, ok := line.Expression.(*ast.IfExpression); ok {
			return true
		}
		return false
	}
	return false
}

func (p *Processor) collapse(parent *ast.IfExpression, child *ast.IfExpression) *ast.IfExpression {
	// If child's consequence is itself a collapsible if, collapse child with grandchild first
	// so the combined condition nests as: parent && (child && grandchild)
	if p.collapsibleIf(child.Consequence) {
		grandchild := child.Consequence.Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression)
		child = p.collapse(child, grandchild)
	}

	node := &ast.IfExpression{}
	// Add the condition of parent to child
	cond := &ast.InfixExpression{Left: parent.Condition, Right: child.Condition, Operator: "&&"}
	node.Condition = cond
	node.Consequence = child.Consequence

	// If elif block add condition of parent
	if child.Elif != nil {
		node.Elif = p.collapse(parent, child.Elif)
	}

	// If Else, convert to elif block and add condition of parent
	if child.Alternative != nil {
		el := &ast.IfExpression{Condition: parent.Condition, Consequence: child.Alternative}
		if node.Elif == nil {
			node.Elif = el
		} else {
			tail := node.Elif
			for tail.Elif != nil {
				tail = tail.Elif
			}
			tail.Elif = el
		}
	}
	return node
}

func (p *Processor) attachElif(n *ast.IfExpression, el *ast.IfExpression) *ast.IfExpression {
	if n.Elif != nil && n.Elif.Condition.String() == el.Condition.String() {
		return n
	} else if n.Elif != nil {
		return p.attachElif(n.Elif, el)
	}
	n.Elif = el
	return n
}

func (p *Processor) formatIndex(n *ast.InfixExpression) string {
	_, okR := n.Right.(*ast.Clock)
	_, okL := n.Left.(*ast.Clock)

	if okR && n.Operator == "-" {
		panic(fmt.Sprintf("negative indexes not possible %s", n.GetToken().Location()))
	}

	if (okR || okL) && n.Operator == "+" {
		panic(fmt.Sprintf("index out of range %s", n.GetToken().Location()))
	}

	if (okR || okL) && n.Operator == "*" {
		panic(fmt.Sprintf("index out of range %s", n.GetToken().Location()))
	}

	// If left and right are numeric it will evaluate
	// and return new node, otherwise just returns the
	// same node
	val := ast.Evaluate(n)
	if fval, okF := val.(*ast.FloatLiteral); okF {
		panic(fmt.Sprintf("index must be a whole number %s", fval.GetToken().Location()))
	}

	if _, ok := val.(*ast.InfixExpression); !ok {
		return val.String()
	}

	var left, right string
	inf := val.(*ast.InfixExpression)
	switch l := inf.Left.(type) {
	case *ast.IntegerLiteral:
		left = l.String()
	case *ast.Clock:
		left = l.String()
	case ast.Nameable:
		left = l.IdString()
	}

	switch r := inf.Right.(type) {
	case *ast.IntegerLiteral:
		right = r.String()
	case *ast.Clock:
		right = r.String()
	case ast.Nameable:
		right = r.IdString()
	}
	return fmt.Sprintf("(%s %s %s)", left, inf.Operator, right)
}

func (p *Processor) walk(n ast.Node) (ast.Node, error) {
	var err error
	var pro ast.Node

	switch node := n.(type) {
	case *ast.Spec:
		// Process statements in three passes so that component state functions
		// can reference instances declared in run-init blocks:
		//   Pass 1: everything except component declarations and assertions
		//           (this includes imports, consts, globals, and the run/init block
		//           which registers instances into p.Instances)
		//   Pass 2: component declarations (instances are now registered)
		//   Pass 3: assertions (same as before)
		var assertIdxs []int
		var componentIdxs []int
		for i, v := range node.Statements {
			if _, ok := v.(*ast.AssertionStatement); ok {
				assertIdxs = append(assertIdxs, i)
				continue
			}
			if ds, ok := v.(*ast.DefStatement); ok {
				if _, isComp := ds.Value.(*ast.ComponentLiteral); isComp {
					componentIdxs = append(componentIdxs, i)
					continue
				}
			}
			pro, err = p.walk(v)
			if err = p.collect(err); err != nil {
				return node, err
			}
			if pro != nil {
				node.Statements[i] = pro.(ast.Statement)
			}
		}
		for _, i := range componentIdxs {
			pro, err = p.walk(node.Statements[i])
			if err = p.collect(err); err != nil {
				return node, err
			}
			if pro != nil {
				node.Statements[i] = pro.(ast.Statement)
			}
		}
		for _, i := range assertIdxs {
			pro, err = p.walk(node.Statements[i])
			if err = p.collect(err); err != nil {
				return node, err
			}
			if pro != nil {
				node.Statements[i] = pro.(ast.Statement)
			}
		}
		return node, err
	case *ast.SpecDeclStatement:
		if p.initialPass {
			p.Specs[node.Name.Spec] = NewSpecRecord()
			p.Specs[node.Name.Spec].SpecName = node.Name.Spec
			p.trail = p.trail.PushSpec(node.Name.Spec)
		} else {
			p.trail = p.trail.PushSpec(node.Name.Spec)
		}
		return node, err
	case *ast.SysDeclStatement:
		if p.initialPass {
			p.Specs[node.Name.Spec] = NewSpecRecord()
			p.Specs[node.Name.Spec].SpecName = node.Name.Spec
			p.trail = p.trail.PushSpec(node.Name.Spec)
		}
		return node, err
	case *ast.ImportStatement:
		pro, err = p.walk(node.Tree)
		if err != nil {
			return node, err
		}
		node.Tree = pro.(*ast.Spec)
		_, p.trail = p.trail.PopSpec()
		return node, err
	case *ast.ConstantStatement:
		if !p.initialPass {
			return node, err
		}

		spec := p.getSpec(p.trail.CurrentSpec())

		// Has this already been defined? Warn and let the new declaration win.
		if _, err := spec.FetchConstant(node.Name.Value); err == nil {
			p.warn(node.Name.GetToken().Location(), fmt.Sprintf("redeclares constant %q; the new declaration takes precedence", node.Name.Value))
		}

		pronm, err := p.walk(node.Name)
		if err != nil {
			return node, err
		}
		node.Name = pronm.(*ast.Identifier)
		pro, err = p.walk(node.Value)
		if err != nil {
			return node, err
		}
		node.Value = pro.(ast.Expression)

		if nm, ok := pro.(ast.Nameable); ok && len(nm.RawId()) == 0 {
			nm.SetId(node.Name.RawId())
		}

		spec.AddConstant(node.Name.Value, pro)
		spec.Index(node.Name.Value, "CONSTANT")
		p.Specs[p.trail.CurrentSpec()] = spec

		return node, err
	case *ast.DefStatement:
		if node.TokenLiteral() != "GLOBAL" {
			p.scope = strings.TrimSpace(node.Name.String())
		} else {
			p.inGlobal = true
		}

		pro, err = p.walk(node.Value)
		if err != nil {
			return node, err
		}
		namepro, err := p.walk(node.Name)
		if err != nil {
			return node, err
		}

		if _, ok := pro.(ast.Nameable); ok && len(pro.(ast.Nameable).RawId()) == 0 {
			pro.(ast.Nameable).SetId(namepro.(ast.Nameable).RawId())
		}

		node.Name = namepro.(*ast.Identifier)
		node.Value = pro.(ast.Expression)

		if _, ok := node.Value.(*ast.StringLiteral); ok || node.Value.TokenLiteral() == "COMPOUND_STRING" {
			id := node.Name.Id()
			spec := p.getSpec(id[0])
			if _, err := spec.FetchGlobal(id[1]); err == nil {
				p.warn(node.Name.GetToken().Location(), fmt.Sprintf("redeclares global %q; the new declaration takes precedence", id[1]))
			}
			spec.AddGlobal(id[1], node.Value)
		} else if node.TokenLiteral() == "GLOBAL" {
			_, isStructInstance := node.Value.(*ast.StructInstance)
			_, isInstance := node.Value.(*ast.Instance)
			if !isStructInstance && !isInstance {
				// Spec-level global with scalar value (not a struct instantiation)
				id := node.Name.Id()
				spec := p.getSpec(id[0])
				if _, err := spec.FetchGlobal(id[1]); err == nil {
					p.warn(node.Name.GetToken().Location(), fmt.Sprintf("redeclares global %q; the new declaration takes precedence", id[1]))
				}
				spec.AddGlobal(id[1], node.Value)
				if p.initialPass {
					spec.Index("GLOBAL", id[1])
				}
			}
		}

		if node.TokenLiteral() == "GLOBAL" {
			p.inGlobal = false
		} else {
			p.scope = ""
		}

		return node, err
	case *ast.StockLiteral:
		if p.structTypes[p.trail.CurrentSpec()] == nil {
			p.structTypes[p.trail.CurrentSpec()] = make(map[string]string)
		}
		p.structTypes[p.trail.CurrentSpec()][p.scope] = "STOCK"

		var properties map[string]ast.Node
		var idx []string
		spec := p.getSpec(p.trail.CurrentSpec())

		if p.initialPass {
			if node.Extends != nil {
				parentSpecName := node.Extends.Spec
				if parentSpecName == "" {
					parentSpecName = p.trail.CurrentSpec()
				}
				parentSpec := p.getSpec(parentSpecName)
				parentFields, ferr := parentSpec.FetchStock(node.Extends.Value)
				if ferr == nil {
					parentKey := strings.Join([]string{parentSpecName, node.Extends.Value}, "_")
					parentOrder := p.StructsPropertyOrder[parentKey]

					var inheritedOrder []string
					for _, fieldName := range parentOrder {
						excluded := false
						for _, ex := range node.Excludes {
							if ex == fieldName {
								excluded = true
								break
							}
						}
						if excluded {
							continue
						}
						if node.GetPropertyIdent(fieldName) != nil {
							continue // child overrides this field
						}
						parentVal, ok := parentFields[fieldName]
						if !ok {
							continue
						}
						cloned, cerr := deepcopy.Anything(parentVal)
						if cerr != nil {
							if err = p.collect(fmt.Errorf("stock %s: failed to clone field %q from parent: %v", p.scope, fieldName, cerr)); err != nil {
								return node, err
							}
							continue
						}
						newIdent := &ast.Identifier{
							Token: ast.Token{
								Type:     "IDENT",
								Literal:  fieldName,
								Position: node.Token.Position,
							},
							Value: fieldName,
							Spec:  p.trail.CurrentSpec(),
						}
						node.Pairs[newIdent] = cloned.(ast.Expression)
						inheritedOrder = append(inheritedOrder, fieldName)
					}
					node.Order = append(inheritedOrder, node.Order...)
					childKey := strings.Join([]string{p.trail.CurrentSpec(), p.scope}, "_")
					p.StructsPropertyOrder[childKey] = node.Order
				}
			}

			node.Pairs, idx = p.namePairs(node.Pairs)
			local := strings.Join([]string{p.trail.CurrentSpec(), p.scope}, "_")
			p.localIdents[local] = idx

			properties = ast.Preparse(node.Pairs)
			spec.AddStock(p.scope, properties)
			spec.Index("STOCK", p.scope)
			p.Specs[p.trail.CurrentSpec()] = spec
			pn := p.buildIdContext(spec.Id())
			node.ProcessedName = pn
		} else {
			properties, err = spec.FetchStock(p.scope)
			if err != nil {
				return node, err
			}
		}

		for _, k := range node.Order {
			v := properties[k]
			p.inFunc = true
			pro, err = p.walk(v)
			if err != nil {
				return node, err
			}
			p.inFunc = false

			ident := node.GetPropertyIdent(k)
			ident.SetId(pro.(ast.Nameable).RawId())

			pron, err := p.walk(ident)
			if err != nil {
				return node, err
			}

			node.Pairs[pron.(*ast.Identifier)] = pro.(ast.Expression)
		}
		properties = ast.Preparse(node.Pairs)
		spec.UpdateStock(p.scope, properties)

		p.scope = ""
		return node, err
	case *ast.FlowLiteral:
		if p.structTypes[p.trail.CurrentSpec()] == nil {
			p.structTypes[p.trail.CurrentSpec()] = make(map[string]string)
		}
		p.structTypes[p.trail.CurrentSpec()][p.scope] = "FLOW"

		var properties map[string]ast.Node
		var idx []string
		spec := p.getSpec(p.trail.CurrentSpec())

		if p.initialPass {
			node.Pairs, idx = p.namePairs(node.Pairs)
			local := strings.Join([]string{p.trail.CurrentSpec(), p.scope}, "_")
			p.localIdents[local] = idx

			properties = ast.Preparse(node.Pairs)
			spec.AddFlow(p.scope, properties)
			spec.Index("FLOW", p.scope)
			p.Specs[p.trail.CurrentSpec()] = spec
			pn := p.buildIdContext(spec.Id())
			node.ProcessedName = pn
		} else {
			properties, err = spec.FetchFlow(p.scope)
			if err != nil {
				return node, err
			}
		}

		for _, k := range node.Order {
			v := properties[k]
			p.inFunc = true
			pro, err = p.walk(v)
			if err != nil {
				return node, err
			}
			p.inFunc = false

			ident := node.GetPropertyIdent(k)
			ident.SetId(pro.(ast.Nameable).RawId())

			pron, err := p.walk(ident)
			if err != nil {
				return node, err
			}

			node.Pairs[pron.(*ast.Identifier)] = pro.(ast.Expression)
		}
		properties = ast.Preparse(node.Pairs)
		spec.UpdateFlow(p.scope, properties)

		p.scope = ""
		return node, err
	case *ast.ComponentLiteral:
		if p.structTypes[p.trail.CurrentSpec()] == nil {
			p.structTypes[p.trail.CurrentSpec()] = make(map[string]string)
		}
		p.structTypes[p.trail.CurrentSpec()][p.scope] = "COMPONENT"

		var properties map[string]ast.Node
		var idx []string
		spec := p.getSpec(p.trail.CurrentSpec())

		if p.initialPass {
			node.Pairs, idx = p.namePairs(node.Pairs)
			local := strings.Join([]string{p.trail.CurrentSpec(), p.scope}, "_")
			p.localIdents[local] = idx

			properties = ast.Preparse(node.Pairs)
			spec.AddComponent(p.scope, properties)
			spec.Index("COMPONENT", p.scope)
			p.Specs[p.trail.CurrentSpec()] = spec
			pn := p.buildIdContext(spec.Id())
			node.ProcessedName = pn
		} else {
			properties, err = spec.FetchComponent(p.scope)
			if err != nil {
				return node, err
			}
		}

		for _, k := range node.Order {
			v := properties[k]
			p.inFunc = true
			p.inState = k
			pro, err = p.walk(v)
			if err != nil {
				return node, err
			}
			p.inFunc = false

			ident := node.GetPropertyIdent(k)
			pron, err := p.walk(ident)
			if err != nil {
				return node, err
			}
			p.inState = ""
			node.Pairs[pron.(*ast.Identifier)] = pro.(ast.Expression)
		}
		properties = ast.Preparse(node.Pairs)
		spec.UpdateComponent(p.scope, properties)

		p.scope = ""
		return node, err
	case *ast.AssertionStatement:
		p.inAssert = true
		pro, err = p.walk(node.Constraint)
		p.inAssert = false
		if err != nil {
			return node, err
		}
		node.Constraint = pro.(*ast.InvariantClause)
		return node, err
	case *ast.InvariantClause:
		l, err := p.walk(node.Left)
		if err != nil {
			return node, err
		}

		r, err := p.walk(node.Right)
		if err != nil {
			return node, err
		}

		node.Left = l.(ast.Expression)
		node.Right = r.(ast.Expression)
		return node, err

	case *ast.ExpressionStatement:
		pro, err = p.walk(node.Expression)
		if err != nil {
			return node, err
		}
		// Dead branch elimination: if the expression was a static IfExpression,
		// walk returns the live BlockStatement directly — forward it up for flattening
		if _, ok := pro.(*ast.BlockStatement); ok {
			return pro, err
		}
		node.Expression = pro.(ast.Expression)
		return node, err
	case *ast.RunStatement:
		p.inGlobal = true
		if node.Inits != nil {
			var initStmts []ast.Statement
			for _, v := range node.Inits.Statements {
				pro, err = p.walk(v)
				if err != nil {
					return node, err
				}
				if block, ok := pro.(*ast.BlockStatement); ok {
					initStmts = append(initStmts, block.Statements...)
				} else {
					initStmts = append(initStmts, pro.(ast.Statement))
				}
			}
			node.Inits.Statements = initStmts

			// The init-block walk above processed function bodies using the template scope
			// (e.g., "ops"). Re-walk all FLOW functions here so body ParameterCall nodes
			// get ProcessedNames under the instance scope (e.g., "inst").
			// This is the same re-walk that explicit ParameterCall processing triggers,
			// but synthesis steps never produce explicit ParameterCalls.
			// Only re-walk when the run block has synthesis (SolvableStep) steps —
			// for regular CallStep blocks the ParameterCall walk below handles everything.
			hasSolvable := false
			for _, step := range node.Steps {
				if _, ok := step.(*ast.SolvableStep); ok {
					hasSolvable = true
					break
				}
			}
			if !p.initialPass && hasSolvable {
				spec := p.getSpec(p.trail.CurrentSpec())
				for _, entry := range spec.Order {
					if entry[0] != "FLOW" {
						continue
					}
					branches, ferr := spec.FetchFlow(entry[1])
					if ferr != nil {
						continue
					}
					for key, nd := range branches {
						fn, ok := nd.(*ast.FunctionLiteral)
						if !ok {
							continue
						}
						rawid := []string{p.trail.CurrentSpec(), entry[1], key}
						proFn, ferr := p.walk(fn)
						if ferr != nil {
							return node, ferr
						}
						spec.UpdateVar(rawid, "FLOW", proFn.(*ast.FunctionLiteral))
					}
				}
			}
		}
		for i, step := range node.Steps {
			switch st := step.(type) {
			case *ast.CallStep:
				for j, pc := range st.Calls {
					n, err := p.walk(pc)
					if err != nil {
						return node, err
					}
					st.Calls[j] = n.(*ast.ParameterCall)
				}
				// If all calls resolve to COMPONENT type, this is a state activation step.
				if allComponentCalls(st.Calls, p) {
					node.Steps[i] = &ast.StateActivation{
						Token:    st.Token,
						Calls:    st.Calls,
						Operator: st.Operator,
					}
				}
			case *ast.IfStep:
				proIf, err := p.walk(st.Expr)
				if err != nil {
					return node, err
				}
				st.Expr = proIf.(*ast.IfExpression)
			case *ast.ParallelFunctions:
				// Identifier-based steps (component names) — no param walk needed.
			}
		}
		p.inGlobal = false
		return node, err
	case *ast.FunctionLiteral:
		oldStruct := p.inStruct
		rawid := node.RawId()
		p.inStruct = rawid[1]

		p.inFunc = true
		pro, err = p.walk(node.Body)
		if err != nil {
			node.Body = pro.(*ast.BlockStatement)
			return node, err
		}
		node.Body = pro.(*ast.BlockStatement)
		p.inFunc = false
		p.inStruct = oldStruct
		return node, err
	case *ast.BlockStatement:
		var statements []ast.Statement
		for _, v := range node.Statements {
			pro, err = p.walk(v)
			if err != nil {
				return node, err
			}
			// Dead branch elimination: if walk returned a BlockStatement, flatten it inline
			if block, ok := pro.(*ast.BlockStatement); ok {
				statements = append(statements, block.Statements...)
			} else {
				statements = append(statements, pro.(ast.Statement))
			}
		}
		node.Statements = statements
		return node, err
	case *ast.InfixExpression:
		if node.TokenLiteral() == "SWAP" {
			return p.walkSwap(node)
		}

		l, err := p.walk(node.Left)
		if err != nil {
			if node.Token.Type == "ASSIGN" {
				return node, fmt.Errorf("illegal assignment %s", node.String())
			}
			return node, err
		}

		r, err := p.walk(node.Right)
		if err != nil {
			return node, err
		}

		node.Left = l.(ast.Expression)
		node.Right = r.(ast.Expression)

		// if node.Token.Type == "COMPOUND_STRING" {
		// 	id := node.Left.(ast.Nameable).Id()
		// 	p.Specs[id[0]].AddGlobal(id[1], node)
		// }
		return node, err

	case *ast.IndexExpression:

		l, err := p.walk(node.Left)
		if err != nil {
			return node, err
		}
		node.Left = l.(ast.Expression)
		var rawid []string
		switch ex := node.Index.(type) {
		case *ast.InfixExpression:
			// Check if this is an SSAN pattern like n+1 or n-1 — pass through without
			// resolving ProcessedName, the compiler's convertAssertVariables handles it.
			if ident, ok := ex.Left.(*ast.Identifier); ok && ident.Value == "n" {
				rawid = node.Left.(ast.Nameable).RawId()
			} else {
				rawid = node.Left.(ast.Nameable).RawId()
				idx := p.formatIndex(ex)
				rawid = append(rawid, idx)
			}
		case *ast.Identifier:
			// SSAN symbolic index `n` — pass through, compiler will convert to ast.SSAN.
			rawid = node.Left.(ast.Nameable).RawId()
		case *ast.IntegerLiteral:
			rawid = node.Left.(ast.Nameable).RawId()
			rawid = append(rawid, node.Index.String())
		default:
			panic(fmt.Sprintf("unsupported syntax for index %s", node.GetToken().Location()))
		}
		node.ProcessedName = rawid
		return node, err

	case *ast.PrefixExpression:
		r, err := p.walk(node.Right)
		if err != nil {
			return node, err
		}

		node.Right = r.(ast.Expression)

		return node, err

	case *ast.IfExpression:
		pro := &ast.IfExpression{}
		cond, err := p.walk(node.Condition)
		if err != nil {
			return node, err
		}

		// Dead branch elimination: if the condition is statically known, return only the live branch
		if result, static := evalStaticCondition(cond.(ast.Expression)); static {
			if result {
				return p.walk(node.Consequence)
			}
			if node.Alternative != nil {
				return p.walk(node.Alternative)
			}
			if node.Elif != nil {
				elif, err := p.walk(node.Elif)
				if err != nil {
					return node, err
				}
				if block, ok := elif.(*ast.BlockStatement); ok {
					return block, err
				}
				stmt := &ast.ExpressionStatement{Expression: elif.(ast.Expression)}
				return &ast.BlockStatement{Statements: []ast.Statement{stmt}}, err
			}
			return &ast.BlockStatement{}, err
		}

		conseq, err := p.walk(node.Consequence)
		if err != nil {
			return node, err
		}

		var innerElif *ast.IfExpression
		if p.collapsibleIf(conseq) {
			pro = p.collapse(node, conseq.(*ast.BlockStatement).Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression))
			innerElif = pro.Elif
		} else {
			pro.Condition = cond.(ast.Expression)
			pro.Consequence = conseq.(*ast.BlockStatement)
		}

		var elif ast.Node
		if node.Elif != nil {
			// Count original outer elif nodes so we can insert innerElif at the
			// right position: after the original elifs, before any else-derived elifs.
			outerElifLen := 0
			for curr := node.Elif; curr != nil; curr = curr.Elif {
				outerElifLen++
			}

			elif, err = p.walk(node.Elif) // Since Elif is an IfExpression we already check for collapsibility
			if err != nil {
				return node, err
			}
			pro.Elif = elif.(*ast.IfExpression)

			if innerElif != nil {
				// Walk to the node just before where else-derived elifs start.
				var prevNode *ast.IfExpression
				currNode := pro.Elif
				for i := 0; i < outerElifLen && currNode != nil; i++ {
					prevNode = currNode
					currNode = currNode.Elif
				}
				// Insert innerElif between prevNode and currNode (else-derived).
				if prevNode != nil {
					prevNode.Elif = innerElif
					if currNode != nil {
						innerTail := innerElif
						for innerTail.Elif != nil {
							innerTail = innerTail.Elif
						}
						innerTail.Elif = currNode
					}
				}
			}
		}

		var alt ast.Node
		if node.Alternative != nil {
			alt, err = p.walk(node.Alternative)
			if err != nil {
				return node, err
			}

			if p.collapsibleIf(alt) {
				el := alt.(*ast.BlockStatement).Statements[0].(*ast.ExpressionStatement).Expression.(*ast.IfExpression)
				if pro.Elif == nil {
					pro.Elif = el
				} else {
					p.attachElif(pro.Elif, el)
				}
				pro.Alternative = nil
			} else {
				pro.Alternative = alt.(*ast.BlockStatement)
			}
		}
		return pro, err

	case *ast.Instance:
		if p.Specs[p.trail.CurrentSpec()] == nil {
			p.Specs[p.trail.CurrentSpec()] = NewSpecRecord()
		}

		order := node.Order

		if p.initialPass {
			pro, err = p.walk(node.Value)
			if err != nil {
				return node, err
			}
			pn := p.buildIdContext(p.trail.CurrentSpec())
			pn = append(pn, node.Name)
			node.Value = pro.(*ast.Identifier)
			node.ProcessedName = pn

			if !node.Complex && p.inGlobal {
				local := strings.Join(pn[0:2], "_")
				p.localIdents[local] = order
			}

			return node, err
		}

		var key string
		importSpec := p.getSpec(node.Value.Spec) //Where the struct definition lives

		spec := p.getSpec(p.trail.CurrentSpec()) //Where the instance is being declared

		if node.ComplexScope != "" {
			key = strings.Join([]string{node.ComplexScope, node.Name}, "_")
		} else if p.scope == "" { //For example if it's initialized in the run block
			key = node.Name
		} else {
			key = strings.Join([]string{p.scope, node.Name}, "_")
		}

		var swaps []ast.Node
		oldScope := p.scope
		p.scope = "" //Just so we can do swaps
		for _, s := range node.Swaps {

			sw, err := p.walk(s)
			if err != nil {
				return node, err
			}
			swaps = append(swaps, sw)
		}
		p.scope = key

		ty := p.structTypes[node.Value.Spec][node.Value.Value]
		var properties map[string]ast.Node
		switch ty {
		case "STOCK":
			reference, err := importSpec.FetchStock(node.Value.Value)
			if err != nil {
				return node, err
			}

			spec.AddInstance(key, reference, ty)
			properties, err = spec.FetchStock(key)
			if err != nil {
				return node, err
			}

			spec.Index("STOCK", key)
			p.Specs[p.trail.CurrentSpec()] = spec

			strkey := strings.Join([]string{node.Value.Spec, node.Value.Value}, "_")
			if spo := p.StructsPropertyOrder[strkey]; len(spo) > len(order) {
				// StructsPropertyOrder may have been expanded by inheritance flattening;
				// always use the fuller list so inherited fields are walked.
				order = spo
			} else if len(order) == 0 {
				order = spo
			}

			pro := &ast.StructInstance{Token: node.Token,
				Spec: p.trail.CurrentSpec(), Name: node.Name,
				Parent:       []string{node.Value.Spec, node.Value.Value},
				Properties:   make(map[string]*ast.StructProperty),
				ComplexScope: node.ComplexScope,
				Swaps:        swaps,
				Order:        order,
				Multiple:     node.Multiple}

			pro.Token.Literal = "STOCK"

			pn := p.buildIdContext(spec.Id())

			var pro2 ast.Node
			properties2 := make(map[string]ast.Node)

			for _, id := range order {
				v := properties[id]
				name := append(pn, id)
				// Looking for more instances
				switch inst := v.(type) {
				case *ast.StructInstance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
					pro2.(ast.Nameable).SetId(name)
					p.Instances[pro2.(ast.Nameable).IdString()] = pro2.(*ast.StructInstance)
				case *ast.Instance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
					pro2.(ast.Nameable).SetId(name)
					p.Instances[pro2.(ast.Nameable).IdString()] = pro2.(*ast.StructInstance)
				default:
					pro2, err = p.walk(v)
					pro2.(ast.Nameable).SetId(name)
				}

				if err != nil {
					return node, err
				}

				token := ast.Token{
					Type:     ast.TokenType("STOCK"),
					Literal:  "STOCK",
					Position: node.Position(),
				}
				properties2[id] = pro2
				property := &ast.StructProperty{Token: token, Value: pro2, Spec: p.trail.CurrentSpec(), Name: id}
				property.ProcessedName = name
				pro.Properties[id] = property
			}
			spec.UpdateStock(key, properties2)
			pro.ProcessedName = pn
			p.Instances[node.IdString()] = pro

			p.scope = oldScope
			return pro, err
		case "FLOW":
			reference, err := importSpec.FetchFlow(node.Value.Value)
			if err != nil {
				return node, err
			}

			spec.AddInstance(key, reference, ty)
			properties, err = spec.FetchFlow(key)
			if err != nil {
				return node, err
			}

			spec.Index("FLOW", key)
			p.Specs[p.trail.CurrentSpec()] = spec

			if len(order) == 0 {
				strkey := strings.Join([]string{node.Value.Spec, node.Value.Value}, "_")
				order = p.StructsPropertyOrder[strkey]
			}

			pro := &ast.StructInstance{Token: node.Token,
				Spec: p.trail.CurrentSpec(), Name: node.Name,
				Parent:       []string{node.Value.Spec, node.Value.Value},
				Properties:   make(map[string]*ast.StructProperty),
				Swaps:        swaps,
				ComplexScope: node.ComplexScope,
				Order:        order,
				Multiple:     node.Multiple}

			pro.Token.Literal = "FLOW"

			var pro2 ast.Node
			properties2 := make(map[string]ast.Node)
			pn := p.buildIdContext(spec.Id())

			for _, id := range order {
				v := properties[id]
				name := append(pn, id)
				// Looking for more instances
				switch inst := v.(type) {
				case *ast.StructInstance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
					pro2.(ast.Nameable).SetId(name)
					p.Instances[pro2.(ast.Nameable).IdString()] = pro2.(*ast.StructInstance)
				case *ast.Instance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
					pro2.(ast.Nameable).SetId(name)
					p.Instances[pro2.(ast.Nameable).IdString()] = pro2.(*ast.StructInstance)

				default:
					pro2, err = p.walk(v)
					pro2.(ast.Nameable).SetId(name)
				}

				if err != nil {
					return node, err
				}

				token := ast.Token{
					Type:     ast.TokenType("FLOW"),
					Literal:  "FLOW",
					Position: node.Position(),
				}
				properties2[id] = pro2
				property := &ast.StructProperty{Token: token, Value: pro2, Spec: p.trail.CurrentSpec(), Name: id}
				property.ProcessedName = name
				pro.Properties[id] = property
			}
			spec.UpdateFlow(key, properties2)
			pro.ProcessedName = pn
			p.Instances[node.IdString()] = pro

			p.scope = oldScope
			return pro, err
		default:
			if err = p.collect(fmt.Errorf("can't find an instance named %s", node.Value.Value)); err != nil {
				return node, err
			}
			return node, nil
		}
	case *ast.StructInstance:
		if p.Specs[p.trail.CurrentSpec()] == nil {
			p.Specs[p.trail.CurrentSpec()] = NewSpecRecord()
		}

		order := node.Order

		var key string
		importSpec := p.getSpec(node.Parent[0]) //Where the struct definition lives

		spec := p.getSpec(p.trail.CurrentSpec()) //Where the instance is being declared

		if node.ComplexScope != "" {
			key = strings.Join([]string{node.ComplexScope, node.Name}, "_")
		} else if p.scope == "" { //For example if it's initialized in the run block
			key = node.Name
		} else {
			key = strings.Join([]string{p.scope, node.Name}, "_")
		}

		parent := node.Parent
		pname := strings.Join(parent[1:], "_")
		ty := p.structTypes[parent[0]][pname]

		var properties map[string]ast.Node
		switch ty {
		case "STOCK":
			reference, err := importSpec.FetchStock(pname)
			if err != nil {
				return node, err
			}
			spec.AddInstance(key, reference, ty)

			if len(node.Properties) > 0 {
				properties = ast.ExtractBranches(node.Properties)
			} else {
				properties, err = spec.FetchStock(key)
				if err != nil {
					return node, err
				}

			}

			spec.Index("STOCK", key)
			p.Specs[p.trail.CurrentSpec()] = spec

			oldScope := p.scope
			p.scope = key

			pn := p.buildIdContext(spec.Id())

			var pro2 ast.Node
			properties2 := make(map[string]ast.Node)
			for _, id := range order {
				v := properties[id]
				name := append(pn, id)
				// Looking for more instances
				switch inst := v.(type) {
				case *ast.StructInstance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
				case *ast.Instance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
				default:
					pro2, err = p.walk(v)
				}

				if err != nil {
					return node, err
				}

				pro2.(ast.Nameable).SetId(name)

				token := ast.Token{
					Type:     ast.TokenType("STOCK"),
					Literal:  "STOCK",
					Position: node.Position(),
				}
				properties2[id] = pro2
				property := &ast.StructProperty{Token: token, Value: pro2, Spec: p.trail.CurrentSpec(), Name: id}
				property.ProcessedName = name
				node.Properties[id] = property
			}
			spec.UpdateStock(key, properties2)
			node.ProcessedName = pn
			p.scope = oldScope

			return node, err
		case "FLOW":
			reference, err := importSpec.FetchFlow(pname)
			if err != nil {
				return node, err
			}

			spec.AddInstance(key, reference, ty)
			if len(node.Properties) > 0 {
				properties = ast.ExtractBranches(node.Properties)
			} else {
				properties, err = spec.FetchFlow(key)
				if err != nil {
					return node, err
				}
			}

			spec.Index("FLOW", key)
			p.Specs[p.trail.CurrentSpec()] = spec

			oldScope := p.scope
			p.scope = key

			var pro2 ast.Node
			properties2 := make(map[string]ast.Node)
			pn := p.buildIdContext(spec.Id())
			for _, id := range order {
				v := properties[id]
				name := append(pn, id)
				// Looking for more instances
				switch inst := v.(type) {
				case *ast.StructInstance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
				case *ast.Instance:
					inst.ComplexScope = key
					pro2, err = p.walk(inst)
				default:
					pro2, err = p.walk(v)
				}

				if err != nil {
					return node, err
				}

				pro2.(ast.Nameable).SetId(name)

				token := ast.Token{
					Type:     ast.TokenType("FLOW"),
					Literal:  "FLOW",
					Position: node.Position(),
				}
				properties2[id] = pro2
				property := &ast.StructProperty{Token: token, Value: pro2, Spec: p.trail.CurrentSpec(), Name: id}
				property.ProcessedName = name

				node.Properties[id] = property
			}
			spec.UpdateFlow(key, properties2)
			node.ProcessedName = pn
			p.scope = oldScope

			return node, err
		default:
			if err = p.collect(fmt.Errorf("can't find a struct instance named %s", node.Parent)); err != nil {
				return node, err
			}
			return node, nil
		}
	case *ast.Identifier:
		var spec *SpecRecord

		// Check to see if this is a constant from
		// an import
		im := p.getSpec(node.Spec)
		_, check := im.FetchConstant(node.Value)
		_, check2 := im.FetchGlobal(node.Value)
		if check == nil || check2 == nil {
			spec = im
		} else {
			spec = p.getSpec(p.trail.CurrentSpec())
			// If the identifier is not in the current spec either, search
			// all imported specs (e.g. a bare constant from an imported spec
			// used inside a system-file component).
			_, curCheck := spec.FetchConstant(node.Value)
			_, curCheck2 := spec.FetchGlobal(node.Value)
			if curCheck != nil && curCheck2 != nil {
				for _, s := range p.Specs {
					if s.Id() == p.trail.CurrentSpec() {
						continue
					}
					_, c1 := s.FetchConstant(node.Value)
					_, c2 := s.FetchGlobal(node.Value)
					if c1 == nil || c2 == nil {
						spec = s
						break
					}
				}
			}
		}
		rawid := p.buildIdContext(spec.Id())

		if p.inFunc {
			// If this variable is not defined in the struct properties
			// (it's scope) then it's a global variable and should be
			// named that way
			local := strings.Join(rawid, "_")
			if util.InStringSlice(p.localIdents[local], node.Value) {
				rawid = append(rawid, node.Value)
			} else {
				rawid = append(rawid[0:1], node.Value) // spec_struct_var -> spec_var
			}
		} else {
			rawid = append(rawid, node.Value)
		}

		node.ProcessedName = rawid
		return node, err

	case *ast.Unknown:
		return node, err

	case *ast.ParameterCall:
		if p.initialPass {
			return node, err
		}
		if node.Value[0] == "this" {
			//Convert this
			rawid := append([]string{p.trail.CurrentSpec(), p.scope}, node.Value[1:]...)
			node.Value = rawid[2:]
			node.ProcessedName = rawid
			thisSpec := p.getSpec(p.trail.CurrentSpec())
			if _, ferr := thisSpec.FetchVar(rawid, "COMPONENT"); ferr != nil {
				if err = p.collect(ferr); err != nil {
					return node, err
				}
			}
			return node, err
		}

		var rawid []string
		var spec *SpecRecord
		// if node.Spec == node.Value[0] {
		// 	node.Value = node.Value[1:]
		// }

		if p.inGlobal {
			spec = p.getSpec(p.trail.CurrentSpec())
			rawid = p.buildIdContext(p.trail.CurrentSpec())
		} else {
			spec = p.getSpec(node.Spec)
			rawid = p.buildIdContext(node.Spec)
		}

		rawid = append(rawid, node.Value...)

		node.ProcessedName = rawid

		// If the call is to a function we need to make
		// sure the names of variables inside the function
		// reflect the namespace scope (eg calling from
		// instances created in the runblock)

		ty, _ := spec.GetStructType(rawid)

		if ty == "NIL" && p.inStruct != "" { // We might be in a function
			rawid2 := append([]string{rawid[0]}, p.inStruct)
			rawid = append(rawid2, rawid[1:]...) //In which case we can find the node by inserting the struct name
			ty, _ = spec.GetStructType(rawid)

			node.ProcessedName = rawid
		}

		if ty == "NIL" {
			// Check whether the user referenced a stock/flow type definition instead of an instance.
			// e.g. "ratelimiter.tokenBucket.tokens" where tokenBucket is a def, not a new'd instance.
			// node.Value[0] may repeat the spec alias, so strip it to get the definition name.
			defName := ""
			if len(node.Value) >= 2 && node.Value[0] == node.Spec {
				defName = node.Value[1]
			} else if len(node.Value) >= 1 {
				defName = node.Value[0]
			}
			if defName != "" {
				var fixedTy string
				if _, ferr := spec.FetchStock(defName); ferr == nil {
					fixedTy = "STOCK"
				} else if _, ferr := spec.FetchFlow(defName); ferr == nil {
					fixedTy = "FLOW"
				}
				if fixedTy != "" {
					if !p.inAssert {
						if err = p.collect(fmt.Errorf("'%s.%s' is a %s type definition, not an instance — %s definitions have no runtime variables. Use an instance created with 'new' instead (e.g. 'instanceName.%s.%s')", node.Spec, defName, strings.ToLower(fixedTy), strings.ToLower(fixedTy), defName, node.Value[len(node.Value)-1])); err != nil {
							return node, err
						}
						return node, nil
					}
					// In an assertion/assumption, referencing a stock/flow definition property
					// is valid. The rawid has a doubled spec prefix because ExitParamCall
					// includes the spec name in node.Value while buildIdContext also prepends
					// it. Fix rawid to the canonical ["spec", "defName", "prop..."] form.
					if node.Value[0] == node.Spec {
						rawid = append([]string{node.Spec, defName}, node.Value[2:]...)
					} else {
						rawid = append([]string{node.Spec, defName}, node.Value[1:]...)
					}
					ty = fixedTy
					node.ProcessedName = rawid
				}
			}
		}

		branch, err := spec.FetchVar(rawid, ty)
		if err != nil {
			return node, err
		}

		// State charts tend to create endless loops by design
		// short-curcuit if we've already processed this node
		brName := branch.(ast.Nameable).RawId()
		if brName[0] == rawid[0] {
			return node, err
		}

		if fn, ok := branch.(*ast.FunctionLiteral); ok {
			var oldScope string
			var oldState string
			if ty == "COMPONENT" {
				oldScope = p.scope
				oldState = p.inState
				p.scope = rawid[1]
				p.inState = rawid[2]
			}

			fn2, err := p.walk(fn)
			if err != nil {
				return node, err
			}
			proFn := fn2.(*ast.FunctionLiteral)
			spec.UpdateVar(rawid, ty, proFn)

			if ty == "COMPONENT" {
				p.scope = oldScope
				p.inState = oldState
			}
		}

		return node, err

	case *ast.ParallelFunctions:
		if p.initialPass {
			return node, err
		}

		for i, v := range node.Expressions {
			// Not sure we ever want this to be anything
			// other than a call actually :/

			n, err := p.walk(v)
			if err != nil {
				return node, err
			}
			node.Expressions[i] = n.(ast.Expression)
		}
		return node, err

	case *ast.BuiltIn:
		if p.initialPass {
			return node, err
		}

		spec := p.getSpec(p.trail.CurrentSpec())
		rawid := []string{spec.Id()}
		rawid = append(rawid, p.scope, p.inState, node.Function)
		node.FromState = p.inState
		node.ProcessedName = rawid

		if node.Function == "advance" {
			pro, err := p.walk(node.Parameters["toState"])
			if err != nil {
				return node, err
			}
			node.Parameters["toState"] = pro.(ast.Operand)
		}

		if node.Function == "leave" || node.Function == "stay" {
			if _, ok := node.Parameters["exitState"]; !ok {
				node.Parameters["exitState"] = &ast.ParameterCall{
					Token:         node.Token,
					Value:         []string{"this", node.FromState},
					ProcessedName: []string{"this", node.FromState},
				}
			}
			pro, err := p.walk(node.Parameters["exitState"])
			if err != nil {
				return node, err
			}
			node.Parameters["exitState"] = pro.(ast.Operand)
		}

		return node, err
	default:
		return node, err
	}
}

func (p *Processor) walkSwap(node *ast.InfixExpression) (ast.Node, error) {
	left, err := p.swapNode(node.Left)
	if err != nil {
		return node, err
	}

	right, err := p.swapNode(node.Right)
	if err != nil {
		return node, err
	}

	node.Left = left.(ast.Expression)
	node.Right = right.(ast.Expression)
	return node, err
}

func (p *Processor) swapNode(node ast.Node) (ast.Node, error) {
	var err error
	if n, ok := node.(*ast.ParameterCall); ok {
		if p.initialPass {
			return n, err
		}
		if n.Value[0] == "this" {
			return nil, fmt.Errorf("incorrect left side value %s", n.Value[0])
		}

		var rawid []string
		rawid = p.buildIdContext(p.trail.CurrentSpec())

		rawid = append(rawid, n.Value...)

		n.ProcessedName = rawid
		return n, err
	}
	return p.walk(node)
}

func (p *Processor) getSpec(name string) *SpecRecord {
	ret := p.Specs[name]
	if ret == nil {
		panic(fmt.Sprintf("no spec named %s", name))
	}
	return ret
}


// evalStaticCondition returns (result, true) if cond can be evaluated at compile time.
func evalStaticCondition(cond ast.Expression) (bool, bool) {
	switch c := cond.(type) {
	case *ast.Boolean:
		return c.Value, true
	case *ast.InfixExpression:
		lf := literalToFloat(c.Left)
		rf := literalToFloat(c.Right)
		if lf == nil || rf == nil {
			return false, false
		}
		switch c.Operator {
		case ">":
			return *lf > *rf, true
		case "<":
			return *lf < *rf, true
		case ">=":
			return *lf >= *rf, true
		case "<=":
			return *lf <= *rf, true
		case "==":
			return *lf == *rf, true
		case "!=":
			return *lf != *rf, true
		}
	}
	return false, false
}

func literalToFloat(e ast.Expression) *float64 {
	switch v := e.(type) {
	case *ast.FloatLiteral:
		f := v.Value
		return &f
	case *ast.IntegerLiteral:
		f := float64(v.Value)
		return &f
	}
	return nil
}

// allComponentCalls returns true if every call in calls resolves to COMPONENT type
// in the current spec, indicating a StateActivation step rather than a flow CallStep.
func allComponentCalls(calls []*ast.ParameterCall, p *Processor) bool {
	if len(calls) == 0 {
		return false
	}
	spec := p.Specs[p.trail.CurrentSpec()]
	if spec == nil {
		return false
	}
	for _, pc := range calls {
		if len(pc.ProcessedName) == 0 {
			return false
		}
		ty, _ := spec.GetStructType(pc.ProcessedName)
		if ty != "COMPONENT" {
			return false
		}
	}
	return true
}
