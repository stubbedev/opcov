package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	methodBeginTransaction = "beginTransaction"
	methodBegin            = "begin"
	methodStart            = "start"
	methodCommit           = "commit"
	methodRollBack         = "rollBack"
	methodMySQLBegin       = "begin_transaction"
	methodTransBegin       = "transBegin"
	methodTransCommit      = "transCommit"
	methodTransRollBack    = "transRollback"
	functionMySQLBegin     = "mysqli_begin_transaction"
	functionMySQLCommit    = "mysqli_commit"
	functionMySQLRollBack  = "mysqli_rollback"

	listedClasses = ", "

	msgOpenTransaction = "an Error such as a TypeError leaves the transaction of %s open, which is only rolled back for %s"
)

type transactionStep uint8

const (
	stepNone transactionStep = iota
	stepBegin
	stepCommit
	stepRollBack
)

// transactionSteps are what PDO, mysqli and those who follow them call the steps of a
// transaction: Doctrine, Laravel, Laminas, Magento, Yii, CakePHP and CodeIgniter. What
// they are called on tells which belong together.
var transactionSteps = [...]struct {
	name string
	step transactionStep
}{
	{methodBeginTransaction, stepBegin},
	{methodBegin, stepBegin},
	{methodStart, stepBegin},
	{methodMySQLBegin, stepBegin},
	{methodTransBegin, stepBegin},
	{functionMySQLBegin, stepBegin},
	{methodCommit, stepCommit},
	{methodTransCommit, stepCommit},
	{functionMySQLCommit, stepCommit},
	{methodRollBack, stepRollBack},
	{methodTransRollBack, stepRollBack},
	{functionMySQLRollBack, stepRollBack},
}

// openTransaction reports a try whose catches roll a transaction back for exceptions, but
// not for an Error that the code within the transaction may throw.
func (a *Analyzer) openTransaction(t ast.Try, points []throwPoint, after *scope) {
	if !a.reports(codes(OpenTransaction)) {
		return
	}
	subject, caught, at := a.rolledBack(t)
	if subject == token.TextNone || !a.flow.anything && !slices.ContainsFunc(points, a.mayBeError) {
		return
	}
	around := a.innermost(t.Span(), holdsOtherCode)
	if a.releasedOtherwise(around, t, subject) {
		return
	}
	if within, ok := a.transactionIn(around, t, subject); ok && a.runsCode(t.Body().Node(), within, subject, after) {
		a.breach(OpenTransaction, at, msgOpenTransaction, subject, a.namesOf(caught))
	}
}

// rolledBack gives what the transaction is on that catches roll back, the classes for which
// they do, and where the last of them names its own, unless one may catch an Error.
func (a *Analyzer) rolledBack(t ast.Try) (subject string, caught []ast.Name, at ast.Span) {
	for _, c := range t.Catches().All() {
		if a.catchesErrors(c) {
			return token.TextNone, nil, ast.Span{}
		}
		rolls := false
		ast.WalkOwnCode(c.Body().Node(), func(n ast.Node) bool {
			if step, on := a.transactionStep(n); step == stepRollBack && (subject == token.TextNone || subject == on) {
				subject = on
				rolls = true
			}
			return !holdsOtherCode(n)
		})
		if rolls {
			at = c.Types().At(0).Span()
			for _, name := range c.Types().All() {
				at.End = name.Span().End
				caught = append(caught, name)
			}
		}
	}
	return subject, caught, at
}

// catchesErrors tells whether a clause takes some Error, or a class that is not known.
func (a *Analyzer) catchesErrors(c ast.Catch) bool {
	failure := a.arena.Named(token.TextError, types.Exact)
	for _, name := range c.Types().All() {
		r, ok := codex.ClassNamed(name, a.src)
		if !ok {
			return true
		}
		if _, known := a.classNamed(r.Name); !known {
			return true
		}
		if caught := a.referred(r); a.check.Contains(caught, failure) || a.check.Contains(failure, caught) {
			return true
		}
	}
	return false
}

func (a *Analyzer) mayBeError(p throwPoint) bool {
	return p.open() || !a.check.Contains(a.arena.Named(token.TextException, types.Exact), p.typ)
}

// transactionStep tells what a call does to a transaction, and what it is called on.
func (a *Analyzer) transactionStep(n ast.Node) (transactionStep, string) {
	var on ast.Expr
	switch n.Kind() {
	case ast.KindMethodCall:
		on = ast.Narrow[ast.MethodCall](n).Object()
	case ast.KindStaticCall:
		on = ast.Narrow[ast.StaticCall](n).Class()
	case ast.KindCall:
		args := ast.Narrow[ast.Call](n).Args()
		if args.IsNil() || args.Args().Len() == 0 {
			return stepNone, token.TextNone
		}
		on = args.Args().At(0).Value()
	}
	if on.IsNil() {
		return stepNone, token.TextNone
	}
	name := a.calledName(n)
	for _, s := range transactionSteps {
		if strings.EqualFold(s.name, name) {
			return s.step, on.Span().Text(a.src.Text)
		}
	}
	return stepNone, token.TextNone
}

// releasedOtherwise tells whether something else may roll the transaction back: a try
// around this one, a finally that uses what it is on, or a connection that was made here
// and closes when the function is left.
func (a *Analyzer) releasedOtherwise(around ast.Node, t ast.Try, subject string) bool {
	root, _, _ := strings.Cut(subject, token.TextObjectOperator)
	released := false
	ast.WalkOwnCode(around, func(n ast.Node) bool {
		switch n.Kind() {
		case ast.KindTry:
			other := ast.Narrow[ast.Try](n)
			if body := other.Body().Span(); other.ID() != t.ID() && (body.Start > t.Span().Start || body.End < t.Span().End) {
				break
			}
			released = released || !other.Finally().IsNil() && strings.Contains(other.Finally().Span().Text(a.src.Text), root)
			for _, c := range other.Catches().All() {
				released = released || other.ID() != t.ID() && a.catchesErrors(c)
			}
		case ast.KindAssign:
			as := ast.Narrow[ast.Assign](n)
			released = released || as.Value().Kind() == ast.KindNew && as.Target().Span().Text(a.src.Text) == subject && as.Target().Kind() == ast.KindVariable
		}
		return !released
	})
	return released
}

// transactionIn gives the part of the try that runs within the transaction.
func (a *Analyzer) transactionIn(around ast.Node, t ast.Try, subject string) (ast.Span, bool) {
	body := t.Body().Span()
	within, begun, ended := ast.Span{Start: body.Start, End: body.End}, false, false
	begins := func(n ast.Node) {
		if n.Span().End <= body.End {
			begun = true
			within.Start = max(body.Start, n.Span().End)
		}
	}
	ast.WalkOwnCode(around, func(n ast.Node) bool {
		if as, ok := ast.As[ast.Assign](n); ok && as.Target().Span().Text(a.src.Text) == subject {
			if step, _ := a.transactionStep(as.Value().Node()); step == stepBegin {
				begins(n)
			}
		}
		switch step, on := a.transactionStep(n); {
		case on != subject:
		case step == stepBegin:
			begins(n)
		case step == stepCommit && begun && !ended && n.Span().Start >= within.Start:
			ended = true
			within.End = min(body.End, n.Span().Start)
		}
		return !holdsOtherCode(n) || n.ID() == around.ID()
	})
	return within, begun && ended && within.Start < within.End
}

// runsCode tells whether the part of the body runs code that is not PHP's own, besides the
// steps of the transaction. Objects are what the variables hold after the body, and one
// whose class is not known is not taken to run any.
func (a *Analyzer) runsCode(body ast.Node, within ast.Span, subject string, after *scope) bool {
	throws, held := a.openThrows(), a.clone(after)
	defer func() {
		a.release(held)
		a.closeThrows(throws)
	}()
	runs := false
	ast.WalkOwnCode(body, func(n ast.Node) bool {
		if step, on := a.transactionStep(n); n.Span().Start >= within.Start && n.Span().End <= within.End && (step == stepNone || on != subject) {
			switch n.Kind() {
			case ast.KindMethodCall:
				runs = a.anyOf(a.quietly(ast.Narrow[ast.MethodCall](n).Object(), held).typ, a.projectObject)
			case ast.KindNew:
				runs = a.anyOf(a.quietly(ast.Narrow[ast.New](n).Expr(), held).typ, a.projectObject)
			case ast.KindStaticCall:
				runs = true
			case ast.KindCall:
				m, ok := a.functionSeen(a.calledName(n))
				runs = !ok || !a.cb.Builtin(m.File())
			}
		}
		return !runs && !holdsOtherCode(n)
	})
	return runs
}

func (a *Analyzer) projectObject(t types.Type) bool {
	if t.Kind() != types.KindNamed {
		return false
	}
	k, ok := a.classNamed(t.Class())
	return !ok || !a.cb.Builtin(k.Decl().File())
}

func holdsOtherCode(n ast.Node) bool {
	return declaresCode(n) || n.Kind() == ast.KindClosure || n.Kind() == ast.KindArrowFunction
}

func (a *Analyzer) namesOf(classes []ast.Name) string {
	texts := make([]string, len(classes))
	for i, class := range classes {
		texts[i] = class.Span().Text(a.src.Text)
	}
	return strings.Join(texts, listedClasses)
}
