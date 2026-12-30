package analyzer

import (
	"slices"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/types"
)

// surroundings are what the code around an expression tells its evaluation, and what is
// noted for that code while it is evaluated. What reads a body anew in the middle of an
// evaluation puts others in their place.
type surroundings struct {
	sources        nativeSources
	sourced        nativeSources
	fluent         fluentCall
	impurity       impurity
	handed         handing
	pureCallee     pureCall
	throwingCall   ast.NodeID
	explicitThrows int
	quiet          int
	otherVersion   bool
	elsewhere      elsewhere
	versions       versionChecks
	performing     int
	rerunning      bool
	disjuncts      int
	awaited        ast.Expr
	testing        bool
	chainEnd       chainEnd
	silent         codeSet
	loopTail       ast.Expr
	undefinedRead  undefinedRead
	reread         issueRange
	testedWhole    ast.NodeID
	outsideRead    codeSet
	madeCaptures   []madeCapture
	closurePriced  types.Type
	pricedFor      ast.NodeID
	pricing        bool
	sends          []lambdaSend
	// strays are the lambdas in an array literal whose keys what takes the array does not declare.
	strays          []ast.NodeID
	branchTarget    ast.Expr
	assigning       pendingAssignment
	newProperty     types.Type
	inferring       []closureSite
	declaring       codex.Class
	callScope       *scope
	callObject      ast.Expr
	receiverOut     types.Type
	chained         bool
	contravariant   bool
	shorted         bool
	taken           takenItem
	narrowing       narrowings
	mapped          int
	mappedInAll     int
	mixedOrigin     mixedOrigin
	creating        ast.Expr
	pursued         ast.Expr
	writing         offsetWriteBack
	declaredFrom    int
	liveExits       int
	deferredUnrolls int
	constants       []written
	ranImplicitly   bool
	within          *scope
	implicitWrites  []implicitWrite
	calledNow       ast.Span
	capturedGiven   *givenValues
	followedCalls   []ast.NodeID
	walking         walking
	unionOpened     bool
	callUnreached   bool
	undeclared      []undeclaredFetch

	forLambda
}

// apart gives surroundings that can be added to without writing over what is added to s.
func (s surroundings) apart() surroundings {
	s.madeCaptures, s.sends, s.strays, s.constants = slices.Clip(s.madeCaptures), slices.Clip(s.sends), slices.Clip(s.strays), slices.Clip(s.constants)
	s.implicitWrites, s.taken.holders, s.undeclared = slices.Clip(s.implicitWrites), slices.Clip(s.taken.holders), slices.Clip(s.undeclared)
	return s
}
