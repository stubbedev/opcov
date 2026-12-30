package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/lexer"
	"github.com/stubbedev/phpkit/names"
	"github.com/stubbedev/phpkit/pcre"
	"github.com/stubbedev/phpkit/phpdoc"
	"github.com/stubbedev/phpkit/symbols"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

// Input is what the analyzer reads of a file: its tree, its source, the names in it resolved and
// its declarations.
type Input struct {
	Tree  *ast.File
	Src   string
	Names *names.Table
	Scan  *codex.File
	// Asks are where to keep what the code of the file asks the codebase for, if anywhere.
	Asks *codex.Asks
}

// Analyzer checks the bodies of files against a codebase. It serves one goroutine at a time.
type Analyzer struct {
	cb         *codex.Codebase
	check      *types.Checker
	arena      *types.Arena
	cases      closedClasses
	evals      *evalCompiler
	severities [MaxCodes]Severity
	enabled    codeSet
	strict     Strictness
	features   Feature
	hooks      hooks

	tree            *ast.File
	doc             phpdoc.Doc
	lambdaDoc       phpdoc.Doc
	src             codex.Source
	file            *codex.File
	issues          []Issue
	pragmas         pragmas
	rec             *recorder
	recording       recorder
	calleeSite      calleeSite
	useSite         calleeSite
	strictTypes     bool
	fn              function
	connected       []ast.Binary
	operandRuns     []operandRun
	untracked       []untrackedItem
	templates       *templateFrame
	spareTemplates  []*templateFrame
	memberNames     map[ast.NodeID]types.Type
	writeFlow       writeFlow
	anonymous       []ast.ClassDecl
	printfFormats   map[string]printfFormat
	printfPieces    []string
	placed          []placeholder
	shapes          map[string]propertyShape
	spareUses       []memberUses
	unknownFrom     int
	visitUnknown    func(types.Type) bool
	returnTarget    func() types.Type
	outs            []written
	overwritten     []overwritten
	learned         []fact
	guards          []guard
	widenedFrom     []variable
	unsettled       int
	listed          factList
	matched         []int32
	cascade         cascade
	declared        []written
	holdsConstants  bool
	checksResources bool
	links           linkTable
	linkBuf         []link
	aliases         aliasStacks
	reached         []int
	places          map[string]int
	marked          []bool
	doubles         []doubledVariable
	sameWay         bool
	propagations    propagations
	apart           map[typePair]types.Type
	ruledOutBy      map[typePair]bool
	factsWeighed    int
	postponed       []types.Type
	postponedIn     map[postponedValue]struct{}
	joinedPairs     map[[2]valued]valued
	mirroredTypes   map[mirroring]types.Type
	shapePairs      []shapePair
	exits           []exit
	flow            flow

	spare            []*scope
	params           []parameter
	pairs            []pairing
	union            unionCall
	argBuf           []argument
	typeBuf          []types.Type
	overriding       overriding
	arrayDepths      map[types.Type]int
	arrayLevels      int
	narrowedSubjects []narrowedSubject
	brought          []broughtMethod
	usedNames        []usedName
	straightEnd      uint32
	reachBuf         []reachedMethod
	boundBuf         []int
	rangeBuf         []types.Range
	floatBuf         []floatInterval
	nativeBuf        []types.Type
	manyKeysSeen     map[types.Type]ast.Span
	keyPlaces        map[types.Type]int
	keptBits         []uint8
	names            *nameTable
	outerNames       []*nameTable
	spareNames       []*nameTable
	spareLast        []*lastNamed
	leading          numbering
	chunks           chunkPool
	references       referencePool
	caughtBefore     types.ClassSet
	syncing          []int32
	beside           []int32
	synced           []int32
	itemsWritten     bool
	tellers          []teller
	keySpans         []ast.Span
	keysSeen         map[types.Type]ast.Span
	bindBuf          []bound
	textBuf          []string
	keyBuf           []byte
	expanded         map[types.Type]types.Type
	asserting        assertingCalls
	lent             []lentValue
	sharing          []ast.NodeID
	called           map[calledKey]calledExit
	leaked           map[codex.Code][]string
	ranHooks         map[codex.Code]ranHook
	calleeWrites     map[calleeKey]calleeWrites
	losses           map[string]*propertyLosses
	lone             map[string]loneParameters
	demands          map[demandsKey][]demanded
	surelyReturns    map[demandsKey]bool
	privateFollows   map[followsKey][]string
	askingObject     map[codex.Member]bool
	askedByPHP       map[codex.Member][]demanded
	failsOnly        map[codex.Member]bool
	spareDemandWalks []*demandWalk
	lasting          []lastingPath
	lossBuffers      lossBuffers
	staticUses       staticUses
	bodyUses         bodyUses
	resultsKept      resultsKept
	classesWritten   map[string]string
	lambdaHeld       []types.Type
	laterWrites      []implicitWrite
	outwritten       map[ast.NodeID]bool
	receiversHeld    []ast.NodeID
	kindsApart       map[taking]kindsApart
	methodUses       methodUses
	declaredNames    numbering
	propertyNames    propertyNames
	useNames         numbering
	calledNames      numbering
	unjoined         []int
	passedUses       passedUses
	setterUntolds    map[string]codex.BodyFlags
	setterWalk       setterWalk
	ownWalk          ownWalk
	codeSearched     int
	hooksSought      int
	keyed            int
	returnsFollowed  int
	namesInherited   int
	siblingsRead     int
	printfUses       []printfUse
	spareScans       []*classScan
	followedReturns  map[followedKey]types.Type
	followedKeys     map[followedKey]*yieldedKeys
	delegates        []declared
	given            map[followedKey]*givenValues
	foreign          foreignCode
	lastItems        itemsFound
	kept             map[propertyKey]handling
	lambdasGiven     map[lambdaKey]*givenValues
	calledPaths      []written
	assigned         []assignment
	widths           propertyWidths
	calledAssigned   []assignment
	writes           []string
	namesLeft        []*bodyNames
	handing          int
	signatures       map[paramsKey][]parameter
	signed           []parameter
	patterns         map[string]*pcre.Pattern
	matchShapes      map[matchedShape]types.Type
	analysed         func(path string) bool
	load             func(path string) Input
	lend             func(in Input, use func(*Analyzer)) bool
	loaded           map[string]Input
	bodiless         map[*codex.File]struct{}
	asks             asks
	shared           *Inferences
	following        *bodyChain
	collected        map[string]*collectedFile
	pure             map[callableKey]bool
	writers          map[callableKey]bool
	lowerNames       map[string]loweredName
	handedDown       map[inheritedCheck][]codex.Lookup
	numLowerNames    loweredName
	usersOf          map[string][]codex.TraitUser
	twin             *twin
	leastTwins       int
	refusedTwin      bool
	targetBuf        []declared
	targetKeys       []callableKey
	declarationBuf   []declaration
	dependencyBuf    []callableKey
	spareEffects     []*effects
	distinct         []Issue
	distinctTexts    []string
	distinctNext     []int
	issueSites       map[issueSite]int
	siteMessages     map[sitedMessage]int
	passCounts       map[issueSite]passCount
	keptBinds        []bound
	heldItems        []valued
	rereads          rereads
	extenders        []Extender
	inferred         inferring

	surroundings
}

// lambdaKind tells whether the code is that of a function within another one.
type lambdaKind uint8

const (
	noLambda lambdaKind = iota
	closureLambda
	arrowLambda
)

type function struct {
	subject    subject
	hooked     string
	member     codex.Member
	throws     codex.Code
	voidThrows bool
	class      codex.Class
	outer      codex.Class
	trait      codex.Class
	inClass    bool
	refers     referring
	static     bool
	// foreign tells that the body is followed to learn whether it runs foreign code.
	foreign     bool
	pure        bool
	yields      [2]types.Type
	yieldedFrom int
	returns     types.Type
	promises    []promise
	declared    types.Type
	sentReturn  types.Type
	body        ast.Block
	closure     bool
	head        bodyHead
	lambda      lambdaKind
	followed    bool
	// received tells that the body is read as the class of the object runs it.
	received    bool
	delegating  ast.NodeID
	generator   generator
	returnsNew  bool
	exits       int
	exit        *scope
	thrown      *thrownCaptures
	assigns     bool
	asksUser    bool
	gotos, back []jumped
	labels      *labelNames
	found       bodyFound
	statics     []staticVar
	// staticObjects are the objects that static properties held which code then wrote to.
	staticObjects []staticObject
	globals       []string
	closures      []closureSite
	captured      []capturedWrite
	effects       *effects
	references    *references
	unrollFactor  int
	judgingItems  bool
	given         *givenValues
	templates     []types.Type
	asksVersion   bool

	capturedKnown       bool
	creating            bool
	creatingKnown       bool
	capturedByReference []string
	aliased             aliasedNames

	// lambdaHeld is where the values begin that the lambdas of the body hold.
	lambdaHeld int
	// lentForGood tells that a callee keeps a reference to a variable of the body.
	lentForGood bool
}

type labelNames struct{ placed, targeted map[string]bool }

type jumped struct {
	label string
	scope *scope
}

type generator uint8

const (
	generatorUnknown generator = iota
	generatorNo
	generatorNested
	generatorYes
)

// New makes an analyzer that asks cb about all files. It serves one goroutine at a time and is
// to be reused for many files.
func New(cb *codex.Codebase, cfg Config) *Analyzer {
	if cfg.Asked != nil {
		cb = cb.View(nil)
	}
	a := &Analyzer{
		cb: cb, check: types.NewChecker(cb), arena: types.NewArena(), arrayDepths: map[types.Type]int{}, recording: recorder{staged: types.NewArena()}, cases: closedClasses{cb: cb},
		severities: cfg.Severities, enabled: cfg.enabled(), strict: cfg.Strict, features: cfg.Features, hooks: newHooks(withBuiltins(cfg.extensions())),
		printfFormats: map[string]printfFormat{}, shapes: map[string]propertyShape{}, expanded: map[types.Type]types.Type{}, apart: map[typePair]types.Type{}, ruledOutBy: map[typePair]bool{}, places: map[string]int{}, joinedPairs: map[[2]valued]valued{}, postponedIn: map[postponedValue]struct{}{}, mirroredTypes: map[mirroring]types.Type{}, asserting: newAssertingCalls(), keysSeen: map[types.Type]ast.Span{}, manyKeysSeen: map[types.Type]ast.Span{}, keyPlaces: map[types.Type]int{}, called: map[calledKey]calledExit{}, signatures: map[paramsKey][]parameter{},
		calleeWrites: map[calleeKey]calleeWrites{}, losses: map[string]*propertyLosses{}, lone: map[string]loneParameters{}, demands: map[demandsKey][]demanded{}, surelyReturns: map[demandsKey]bool{}, privateFollows: map[followsKey][]string{}, askingObject: map[codex.Member]bool{}, askedByPHP: map[codex.Member][]demanded{}, failsOnly: map[codex.Member]bool{}, staticUses: staticUses{places: map[staticKey]int32{}}, bodyUses: bodyUses{bodies: map[readBody]usesOfBody{}, names: newNumbering()}, resultsKept: resultsKept{calls: map[ast.NodeID]resultClasses{}}, classesWritten: map[string]string{}, kindsApart: map[taking]kindsApart{}, declaredNames: newNumbering(), useNames: newNumbering(), leading: newNumbering(), propertyNames: propertyNames{numbering: newNumbering()}, calledNames: newNumbering(), methodUses: newMethodUses(), passedUses: passedUses{places: map[codex.Param]int{}}, leaked: map[codex.Code][]string{}, ranHooks: map[codex.Code]ranHook{}, setterUntolds: map[string]codex.BodyFlags{}, followedReturns: map[followedKey]types.Type{}, followedKeys: map[followedKey]*yieldedKeys{}, given: map[followedKey]*givenValues{}, foreign: foreignCode{known: map[followedKey]foreignRun{}, reaches: map[string]bool{}, destructible: map[string]spread{}}, kept: map[propertyKey]handling{}, lambdasGiven: map[lambdaKey]*givenValues{},
		pragmas: pragmas{tools: cfg.Pragmas}, patterns: map[string]*pcre.Pattern{}, matchShapes: map[matchedShape]types.Type{}, analysed: cfg.Analysed, collected: map[string]*collectedFile{}, lowerNames: map[string]loweredName{}, handedDown: map[inheritedCheck][]codex.Lookup{}, usersOf: map[string][]codex.TraitUser{},
		load: cfg.Load, shared: cfg.Inferences, asks: asks{tell: cfg.Asked, told: map[fileAsk]struct{}{}}, loaded: map[string]Input{}, bodiless: map[*codex.File]struct{}{}, leastTwins: leastTwins, extenders: cfg.Extenders,
	}
	a.normalize(a.arena)
	a.normalize(a.recording.staged)
	if a.lend = cfg.Lend; a.lend == nil {
		a.lend = func(_ Input, use func(*Analyzer)) bool {
			use(New(cb, cfg))
			return true
		}
	}
	if a.analysed == nil {
		a.analysed = func(string) bool { return true }
	}
	a.visitUnknown, a.returnTarget = a.collectUnknown, a.sentToReturn
	return a
}

// File analyses a file for its issues alone, which are valid until the next call.
func (a *Analyzer) File(in Input) Result {
	a.arena.Reset()
	a.run(in)
	a.leaveFile()
	return Result{issues: a.issues}
}

// Inspect analyses a file and also records its types and variables in the result, whose
// types are in dst. The result stays valid after the next call. What the code uses, which
// Uses, Callees, Throws, Origins and Text tell, is worked out by analysing the file once more
// when one of them is first asked, with an analyzer that Config.Lend gives.
func (a *Analyzer) Inspect(in Input, dst *types.Arena) Result {
	r := a.inspect(in, dst, false)
	r.inspection.later = &tracing{in: in, lend: a.lend}
	return r
}

// InspectUses is Inspect for a caller that is going to ask what the code uses.
func (a *Analyzer) InspectUses(in Input, dst *types.Arena) Result { return a.inspect(in, dst, true) }

// Unsettled tells how often a loop, or a jump back, of the files analysed so far still changed what
// is known after its last round. Variables whose types it changed hold any value of their kinds then.
func (a *Analyzer) Unsettled() int { return a.unsettled }

func (a *Analyzer) inspect(in Input, dst *types.Arena, traced bool) Result {
	a.normalize(dst)
	a.arena.Reset()
	a.rec = &a.recording
	defer func() {
		a.recording.release()
		a.rec = nil
		a.leaveFile()
	}()
	a.rec.begin(in, a.arena, dst, traced)
	a.run(in)
	return a.rec.finish(a.issues, dst)
}

// forgetTypes drops the types kept to not make them again.
func (a *Analyzer) forgetTypes() {
	clear(a.arrayDepths)
	a.propagations = propagations{}
	clear(a.apart)
	clear(a.ruledOutBy)
	clear(a.joinedPairs)
	a.lastItems = itemsFound{}
	clear(a.mirroredTypes)
	clear(a.expanded)
	clear(a.matchShapes)
	clear(a.signatures)
	clear(a.kindsApart)
	a.signed = a.signed[:0]
	a.forgetFollowed()
}

// forgetFollowed drops what following the bodies of calls gave.
func (a *Analyzer) forgetFollowed() {
	clear(a.called)
	clear(a.followedReturns)
	clear(a.followedKeys)
	clear(a.given)
	clear(a.foreign.known)
	clear(a.foreign.reaches)
	clear(a.kept)
	clear(a.lambdasGiven)
	clear(a.calleeWrites)
	clear(a.losses)
	clear(a.lone)
	clear(a.demands)
	clear(a.surelyReturns)
	clear(a.privateFollows)
	clear(a.askingObject)
	a.staticUses.reset()
	a.bodyUses.reset()
	clear(a.classesWritten)
	a.foreign.resetDestructible()
	a.methodUses.reset()
}

func (a *Analyzer) normalize(arena *types.Arena) {
	arena.NormalizeAgainst(a.cb)
	arena.KeepArraysApart(a.features&FeatureKeepArraysApart != 0)
	arena.MarkJoinedMixed(a.enabled.has(MissingClosureReturnType))
	arena.KeepSignatures(a.infersAsPsalm())
	a.check.KeepTemplateKeysApart(a.infersAsPsalm())
	a.check.CompareLateArguments(a.infersAsPsalm())
}

// begin forgets what the last file left behind and turns to the one given.
func (a *Analyzer) begin(in Input) {
	a.tree, a.issues, a.src, a.file, a.fn = in.Tree, a.issues[:0], codex.Source{Path: in.Scan.Path(), Text: in.Src, Names: in.Names}, in.Scan, function{}
	a.declaring = codex.Class{}
	a.asks.own = in.Asks
	a.noteIn(in.Asks)
	a.anonymous = a.anonymous[:0]
	a.constants, a.holdsConstants, a.checksResources = a.constants[:0], false, false
	a.versions, a.elsewhere = versionChecks{}, elsewhere{}
	a.links.entries = a.links.entries[:0]
	a.aliases.reset()
	a.forgetTypes()
	clear(a.printfFormats)
	a.printfPieces, a.placed = a.printfPieces[:0], a.placed[:0]
	a.asserting.clear()
	a.lent, a.sharing = a.lent[:0], a.sharing[:0]
	clear(a.setterUntolds)
	clear(a.leaked)
	clear(a.ranHooks)
	clear(a.outwritten)
	a.ranImplicitly, a.implicitWrites, a.laterWrites, a.within = false, a.implicitWrites[:0], a.laterWrites[:0], nil
	a.passedUses.reset()
	a.propertyNames.reset()
	a.calledPaths = a.calledPaths[:0]
	a.calledAssigned = a.calledAssigned[:0]
	a.hooks.noted = a.hooks.noted[:0]
	a.flow.points, a.flow.anything, a.flow.open, a.flow.noted = a.flow.points[:0], false, false, a.flow.noted[:0]
	a.flow.clauses, a.flow.atMost = a.flow.clauses[:0], thrownAtMost{}
	a.flow.evaluated, a.flow.replaced = a.flow.evaluated[:0], a.flow.replaced[:0]
	a.flow.mixed.reset()
	a.flow.doubts = false
	if f := a.collected[in.Scan.Path()]; f != nil {
		f.empty()
	}
	a.declarationBuf, a.dependencyBuf = a.declarationBuf[:0], a.dependencyBuf[:0]
	clear(a.usersOf)
	a.pure, a.writers = nil, nil
	a.pragmas.parse(in.Tree, in.Src)
	a.strictTypes = in.Scan.StrictTypes()
	clear(a.asks.told)
}

func (a *Analyzer) run(in Input) {
	a.begin(in)
	a.inferred.forget()
	for i := range in.Scan.Issues() {
		a.report(named(InvalidDocblock, i.Span(), i.Message()))
	}
	top := a.enterBody()
	top.watched.unlisted = true
	top.set(argv, certain(a.arena.List(a.arena.String(0), types.NonEmptySize)))
	top.set(argc, certain(a.arena.IntRange(types.Range{Min: 1, HasMin: true})))
	a.namesInUse(in.Tree.Program())
	a.fileWhitespace(in.Tree.Program().Stmts())
	a.tagNames(in.Tree.Program())
	a.fn.closures = a.closuresOfFile(in.Tree.Program(), top)
	mixed := a.flow.mixed.nest()
	a.fileCode(in.Tree.Program(), top)
	a.reportMixedAssignments(mixed)
	a.notesReleased(in.Tree.Program().Node(), 0, top, everyVariable)
	a.leaveBody(top)
	for n := len(a.anonymous); n > 0; n = len(a.anonymous) {
		c := a.anonymous[n-1].Node()
		a.anonymous = a.anonymous[:n-1]
		decl, _ := symbols.ClassDeclOf(c)
		a.classDecl(c, decl)
	}
	a.keepDeclarations()
	if a.enabled.has(UnusedPragma) {
		for _, p := range a.pragmas.unused() {
			a.issues = append(a.issues, Issue{Code: UnusedPragma, Severity: a.severities[UnusedPragma], Span: p.span, name: p.span.Text(in.Src)})
		}
	}
}

var (
	undeclaredCodes = codes(NonExistentProperty, NonExistentMagicProperty)
	unsetReadCodes  = testedOffsetCodes.union(codes(UndefinedVariable, PossiblyUndefinedVariable))
	unsetFetchCodes = unsetReadCodes.union(codes(PossiblyNullPropertyAccess))
	issetReadCodes  = codes(UndefinedVariable, PossiblyUndefinedVariable, NullPropertyAccess, PossiblyNullPropertyAccess, PossiblyInvalidPropertyAccess, UnnecessaryNullsafe).union(testedOffsetCodes)
	argumentCodes   = codes(InvalidArgument, PossiblyInvalidArgument, UnresolvableArgument, ImplicitStringCast)
	callCodes       = argumentCodes.union(codes(TooFewArguments, TooManyArguments))
	returnCodes     = codes(InvalidReturnStatement, PossiblyInvalidReturnStatement, VoidReturnValue, NeverReturnStatement)
	classCodes      = codes(NonExistentClass)
)

func (a *Analyzer) report(i Issue) {
	if !a.reportable(i) || a.repeatsRead(i) || a.onlyHere(i) {
		return
	}
	i.Severity = a.severities[i.Code]
	a.issues = append(a.issues, i)
}

type issueRange struct{ from, to int }

func (a *Analyzer) repeatsRead(i Issue) bool {
	if i.Code == MixedArrayAccess && a.infersAsPsalm() {
		return false
	}
	return slices.ContainsFunc(a.issues[a.reread.from:a.reread.to], i.tellsSame)
}

func (a *Analyzer) reportedWithin(within ast.Span, cs codeSet, at ast.Span) bool {
	for i := len(a.issues) - 1; i >= 0 && a.issues[i].Span.Start >= within.Start; i-- {
		if a.issues[i].Span == at && cs.has(a.issues[i].Code) {
			return true
		}
	}
	return false
}

func (a *Analyzer) reportable(i Issue) bool {
	return a.quiet == 0 && a.enabled.has(i.Code) && !a.silent.has(i.Code) && !a.suppressed(i)
}

func (a *Analyzer) silence(cs codeSet) codeSet {
	outer := a.silent
	a.silent = a.silent.union(cs)
	return outer
}

type undefinedRead uint8

const (
	definedRead undefinedRead = iota
	unsetRead
	unsetPropertyRead
	issetRead
)

func (r undefinedRead) unsets() bool { return r == unsetRead || r == unsetPropertyRead }

func (r undefinedRead) silenced() codeSet {
	switch r {
	case issetRead:
		return issetReadCodes
	case unsetPropertyRead:
		return unsetFetchCodes
	}
	return unsetReadCodes
}

type undefinedReadScope struct {
	silent  codeSet
	outside codeSet
	read    undefinedRead
}

func (a *Analyzer) enterUndefinedRead(read undefinedRead) undefinedReadScope {
	outer := a.undefinedReadScope()
	if a.undefinedRead == definedRead {
		a.outsideRead = a.silent
	}
	a.silence(read.silenced())
	a.undefinedRead = read
	return outer
}

func (a *Analyzer) enterExistenceTest() undefinedReadScope {
	outer := a.enterUndefinedRead(issetRead)
	if a.infersAsPsalm() {
		a.silence(codes(MixedArrayAccess))
	}
	return outer
}

func (a *Analyzer) enterUnset(target ast.Expr) undefinedReadScope {
	if target.Kind() == ast.KindPropertyFetch && !a.infersAsPsalm() {
		return a.enterUndefinedRead(unsetPropertyRead)
	}
	return a.enterUndefinedRead(unsetRead)
}

func (a *Analyzer) readsMissingProperty() bool {
	switch a.undefinedRead {
	case issetRead, unsetPropertyRead:
		return false
	case unsetRead:
		return !a.infersAsPsalm()
	}
	return true
}

func (a *Analyzer) undefinedReadScope() undefinedReadScope {
	return undefinedReadScope{silent: a.silent, outside: a.outsideRead, read: a.undefinedRead}
}

func (a *Analyzer) leaveReadChain() undefinedReadScope {
	outer := a.undefinedReadScope()
	if a.undefinedRead != definedRead {
		a.silent, a.undefinedRead = a.outsideRead, definedRead
	}
	return outer
}

func (a *Analyzer) mayBeAbsent(k codex.ClassLike) bool {
	return a.undefinedRead == issetRead && !a.cb.Final(k.Name())
}

func (a *Analyzer) leaveUndefinedRead(outer undefinedReadScope) {
	a.silent, a.outsideRead, a.undefinedRead = outer.silent, outer.outside, outer.read
}

// tells tells whether this walk of the code is the one that decides what is said of it.
func (a *Analyzer) tells() bool { return a.quiet == 0 && !a.fn.judgingItems }

func (a *Analyzer) reports(cs codeSet) bool { return a.quiet == 0 && a.enabled.intersects(cs) }

func (a *Analyzer) paramType(t types.Type, flags symbols.Flags) types.Type {
	if t.IsNil() {
		t = a.arena.Mixed(types.MixedAny)
	}
	t = a.expand(t)
	switch {
	case flags&symbols.Variadic == 0:
		return t
	case flags&symbols.Positional != 0 || a.cb.Version() < token.PHP80:
		return a.arena.List(t, types.MaybeEmpty)
	}
	key := a.argumentKey()
	if a.infersAsPsalm() {
		key = a.arena.Benevolent(key)
	}
	return a.arena.Array(key, t, types.MaybeEmpty)
}

func (a *Analyzer) argumentKey() types.Type {
	return a.arena.Union(a.arena.IntRange(types.Range{HasMin: true}), a.arena.String(0))
}

func (a *Analyzer) declaration(n ast.Node, s *scope) bool {
	decl, declaresClass := symbols.ClassDeclOf(n)
	fd, declaresFunction := ast.As[ast.FunctionDecl](n)
	if !declaresClass && !declaresFunction {
		return false
	}
	if a.quiet > 0 || a.fn.followed {
		return true
	}
	outer, constants := a.otherVersion, a.inheritConstants(s)
	a.otherVersion = outer || a.infersAsPsalm() && a.releasesReaching(s).only
	switch {
	case declaresFunction:
		a.functionDecl(fd)
	case !decl.Name.IsNil():
		a.unknownAncestors(decl.Span, s)
		a.classDecl(n, decl)
	}
	a.otherVersion, a.constants = outer, a.constants[:constants]
	return true
}

func (a *Analyzer) functionDecl(fd ast.FunctionDecl) {
	if fd.Name().IsNil() || fd.Body().IsNil() {
		return
	}
	if a.fn.subject.name != token.TextNone {
		a.breach(NestedFunction, fd.Span(), msgNestedFunction, fd.Name().Span().Text(a.src.Text))
	}
	fn, ok := a.file.FunctionAt(fd.Span())
	if !ok {
		return
	}
	a.checkDeclaration(Declaration{Kind: FunctionDeclaration, Member: fn, Node: fd.Node()})
	a.noDiscardTarget(fn, fd.ReturnType(), subject{name: fn.Name()})
	a.functionGenerics(fn)
	a.functionMissingTypes(fn)
	a.memberTemplateArguments(fn, memberHead(fn))
	a.memberTemplateBounds(fn, codex.Class{}, memberHead(fn))
	a.unknownParamTags(fd.Doc(), fd.Params(), memberHead(fn))
	a.attributesOn(fd.Attrs(), attributePlace{target: targetFunction, name: placeFunction})
	a.signatureDeclared(fd.Params(), fd.ReturnType())
	a.paramInitializers(fd.Params(), fn.Name())
	a.templateTags(fn.Templates(), subject{name: fn.Name()}, memberHead(fn))
	a.variantTemplates(fn, subject{name: fn.Name()}, memberHead(fn))
	a.memberTemplates(fn, codex.ClassLike{}, memberHead(fn))
	a.memberTags(fn, codex.ClassLike{}, memberHead(fn))
	if a.enabled.has(InvalidDocblockTag) {
		a.resolvableMember(fn, subject{name: fn.Name()}, memberHead(fn))
	}
	a.misplacedVarTag(fd.Doc(), token.TextFunction, memberHead(fn))
	a.functionAliasTags(fn, codex.Class{}, fd.Doc())
	a.docblockSignature(fn, a.arena.Import, memberHead(fn))
	a.assertTags(fn, a.memberParams(fn), types.Type{}, memberHead(fn))
	f, s := a.functionEntry(fn, fd)
	f.promises = a.promises(fn, f.subject, a.arena.Import)
	a.purityTags(fn, codex.Class{})
	f.effects = a.functionEffects(fn, fd.Body())
	a.declare(a.functionCallable(fn.Name()), a.watched(f, fd.Body(), s))
	a.leaveBody(s)
}

func (a *Analyzer) functionEntry(fn codex.Member, fd ast.FunctionDecl) (function, *scope) {
	s := a.enterBody()
	params := a.memberParams(fn)
	a.bindParams(params, fd.Params(), s)
	return function{references: a.referencesOf(params, fd.Body()), subject: subject{name: fn.Name()}, member: fn, throws: fn.Code(), voidThrows: declaresVoidThrows(fn.Code()), returns: a.functionReturnType(fn), pure: a.checkedPure(fn, codex.Class{}), head: bodyHead{params: fd.Params(), returnsRef: fd.ByRef()}}, s
}

func (a *Analyzer) classDecl(n ast.Node, decl symbols.ClassDecl) {
	k, ok := a.declaredClass(decl.Span)
	if !ok {
		return
	}
	outer, outerClass := a.src.In, a.declaring
	a.src.In, a.declaring = k.Decl().Enclosing(), k
	trait := k.Decl().Kind() == symbols.Trait
	contexts := []codex.Class{k}
	if trait {
		contexts = a.traitUsers(k)
	}
	mark := len(a.issues)
	a.declarations(k, decl, contexts)
	a.classMissingTypes(k, contexts)
	a.classVariance(k, contexts)
	a.classTemplateArguments(k.Decl(), contexts)
	if trait {
		a.issues = append(a.issues[:mark], a.distinctIssues(a.issues[mark:])...)
	}
	a.classTemplateTags(k.Decl(), contexts)
	a.aliasTemplateArguments(k.Decl(), contexts)
	uses := a.memberUses(k, decl)
	outerNames := a.memberNames
	switch {
	case !uses.awaitsNames():
		uses.report()
	case outerNames == nil:
		a.memberNames = map[ast.NodeID]types.Type{}
	}
	a.requirements(k)
	a.classAttributes(k, decl.Attrs)
	if len(contexts) > 0 {
		for _, m := range decl.Members.All() {
			a.memberAttributes(m)
		}
	}
	a.classTags(k.Decl())
	if !trait {
		a.misplacedVarTag(decl.Doc, decl.Kind.String(), headOf(k.Decl()))
	}
	a.circularAliases(k.Decl())
	if len(contexts) > 0 {
		a.assertsOutsideFunctions(k, decl)
	}
	a.classAliasTags(k, decl.Doc, len(contexts) > 0)
	a.declarationHooks(k, n, decl.Members)
	a.memberHookDocs(decl.Members)
	for _, m := range decl.Members.All() {
		method, ok := ast.As[ast.Method](m)
		if !ok {
			continue
		}
		a.unknownParamTags(method.Doc(), method.Params(), ast.Span{Start: method.Span().Start, End: method.Name().Span().End})
		a.misplacedVarTag(method.Doc(), ownerMethod, ast.Span{Start: method.Span().Start, End: method.Name().Span().End})
		if len(contexts) > 0 {
			a.signatureDeclared(method.Params(), method.ReturnType())
		}
		if look, ok := k.Method(method.Name().Span().Text(a.src.Text)); ok {
			if strings.EqualFold(look.Name(), token.TextConstructor) {
				a.parentConstructed(k, method)
			}
			a.noDiscardTarget(look.Member(), method.ReturnType(), subject{class: k.Name(), name: look.Name()})
			if len(contexts) > 0 {
				a.functionAliasTags(look.Member(), k, method.Doc())
			}
		}
	}
	if trait {
		a.traitBodies(k, decl, contexts)
	} else {
		outerWidths := a.widths
		a.widths = a.propertyWidths(k, decl.Members)
		a.methodBodies(k, codex.Class{}, decl)
		a.tooWideProperties()
		a.widths = outerWidths
	}
	if uses.awaitsNames() {
		uses.resolve(uses.dynamic, a.memberNames)
		uses.report()
	}
	a.leaveUses(uses)
	a.memberNames = outerNames
	a.src.In, a.declaring = outer, outerClass
}

func (a *Analyzer) rescoped(k codex.Class) func() {
	if k == (codex.Class{}) {
		return func() {}
	}
	in, declaring, class, outer, inClass := a.src.In, a.declaring, a.fn.class, a.fn.outer, a.fn.inClass
	a.src.In, a.declaring = k.Decl().Enclosing(), k
	if inClass {
		a.fn.outer = class
	}
	a.fn.class, a.fn.inClass = k, true
	return func() {
		a.src.In, a.declaring = in, declaring
		a.fn.class, a.fn.outer, a.fn.inClass = class, outer, inClass
	}
}

func (a *Analyzer) methodBodies(k, trait codex.Class, decl symbols.ClassDecl) {
	outer := a.walking
	a.walking = walking{class: k, trait: trait, members: decl.Members}
	defer func() { a.leaveWalk(outer) }()
	constructor, constructs := a.guardingConstructor(k, decl.Members)
	if constructs {
		a.methodBody(k, trait, constructor)
	}
	for _, m := range decl.Members.All() {
		a.memberInitializers(m)
		if method, ok := ast.As[ast.Method](m); ok && !method.Body().IsNil() && (!constructs || method != constructor) {
			a.methodBody(k, trait, method)
		}
	}
	a.propertyHookBodies(k, trait, decl.Members)
}

func (a *Analyzer) guardingConstructor(k codex.Class, members ast.Nodes[ast.Member]) (ast.Method, bool) {
	for _, m := range members.All() {
		method, ok := ast.As[ast.Method](m)
		if !ok || method.Body().IsNil() || !strings.EqualFold(method.Name().Span().Text(a.src.Text), token.TextConstructor) {
			continue
		}
		return method, a.setsReadonly(k) || a.checksExistence(method.Body())
	}
	return ast.Method{}, false
}

func (a *Analyzer) methodBody(k, trait codex.Class, m ast.Method) {
	a.walking.current = m.Name().Span().Text(a.src.Text)
	if a.twin != nil {
		a.twinMethod(k, trait, m)
		return
	}
	a.method(k, trait, m)
}

var consensusCodes = codes(RedundantCondition, ImpossibleCondition, NonNullableCoalesce, AbsentCoalescedOffset, ImpossibleCoalesce, RedundantIsset, ImpossibleIsset, RedundantEmpty, ImpossibleEmpty, MatchNotExhaustive, RedundantSwitchCase, ImpossibleSwitchCase, UnnecessaryCoalesce, UnreachableCode).union(writeFlowCodes)

func (a *Analyzer) traitUsers(trait codex.Class) []codex.Class {
	users := a.analysedUsers(trait.Name())
	out := make([]codex.Class, len(users))
	for i, u := range users {
		out[i] = a.cb.Declared(u.Class)
	}
	return out
}

func (a *Analyzer) traitBodies(trait codex.Class, decl symbols.ClassDecl, users []codex.Class) {
	mark := len(a.issues)
	var passes []int
	twins := a.twinsOf(users, decl)
	for i, user := range users {
		passes = append(passes, len(a.issues))
		a.src.In, a.declaring = user.Decl().Enclosing(), user
		a.strictTypes = user.Decl().File().StrictTypes()
		if a.rec == nil {
			a.methodBodies(user, trait, decl)
			continue
		}
		a.rec.enterUser()
		leave := func() {}
		if twins != nil {
			leave = a.enterTwin(&twins[i])
		}
		a.methodBodies(user, trait, decl)
		leave()
		a.rec.leaveUser()
	}
	if a.rec != nil && len(users) > 0 {
		a.rec.leaveTrait()
	}
	a.src.In, a.declaring = trait.Decl().Enclosing(), trait
	a.strictTypes = a.file.StrictTypes()
	if len(passes) == 0 {
		a.report(named(TraitUnused, decl.Name.Span(), trait.Name()))
		return
	}
	a.mergePasses(passes, mark)
}

func (a *Analyzer) mergePasses(passes []int, mark int) {
	reporting, distinct := a.passesReporting(a.issues[mark:], passes, mark), a.distinctIssues(a.issues[mark:])
	a.issues = a.issues[:mark]
	for _, issue := range distinct {
		if consensusCodes.has(issue.Code) && reporting[siteOf(issue)].passes != len(passes) {
			continue
		}
		a.issues = append(a.issues, issue)
	}
}

type issueSite struct {
	span ast.Span
	code Code
}

func siteOf(issue Issue) issueSite { return issueSite{span: issue.Span, code: issue.Code} }

type sitedMessage struct {
	site    issueSite
	message string
}

type passCount struct{ passes, last int }

const (
	noIssue = -1 - iota
	unsaidIssue
)

func (a *Analyzer) distinctIssues(issues []Issue) []Issue {
	out, messages, next := a.distinct[:0], a.distinctTexts[:0], a.distinctNext[:0]
	if a.issueSites == nil {
		a.issueSites, a.siteMessages = map[issueSite]int{}, map[sitedMessage]int{}
	}
	sites, said := a.issueSites, a.siteMessages
	clear(sites)
	clear(said)
	for _, issue := range issues {
		site := siteOf(issue)
		first, held := sites[site]
		if !held {
			sites[site] = len(out)
			out, messages, next = append(out, issue), append(messages, token.TextNone), append(next, unsaidIssue)
			continue
		}
		if next[first] == unsaidIssue {
			messages[first], next[first] = out[first].Message(), noIssue
			said[sitedMessage{site, messages[first]}] = first
		}
		key := sitedMessage{site, issue.Message()}
		head, known := said[key]
		if !known {
			head = noIssue
		}
		if repeats(issue, out, next, head) {
			continue
		}
		said[key] = len(out)
		out, messages, next = append(out, issue), append(messages, key.message), append(next, head)
	}
	a.distinct, a.distinctTexts, a.distinctNext = out, messages, next
	return out
}

func repeats(issue Issue, kept []Issue, next []int, at int) bool {
	for ; at != noIssue; at = next[at] {
		if !issue.differsInClass(kept[at]) {
			return true
		}
	}
	return false
}

func (a *Analyzer) passesReporting(issues []Issue, passes []int, mark int) map[issueSite]passCount {
	if a.passCounts == nil {
		a.passCounts = map[issueSite]passCount{}
	}
	reporting := a.passCounts
	clear(reporting)
	for pass, start := range passes {
		end := mark + len(issues)
		if pass+1 < len(passes) {
			end = passes[pass+1]
		}
		for _, issue := range issues[start-mark : end-mark] {
			if !consensusCodes.has(issue.Code) {
				continue
			}
			site := siteOf(issue)
			if r := reporting[site]; r.passes == 0 || r.last != pass {
				reporting[site] = passCount{passes: r.passes + 1, last: pass}
			}
		}
	}
	return reporting
}

func distinctReports(issues []Issue) []Issue {
	out := issues[:0]
	for _, issue := range issues {
		if !slices.Contains(out, issue) {
			out = append(out, issue)
		}
	}
	return out
}

func (a *Analyzer) classNamed(name string) (codex.Class, bool) {
	if d := a.declaring; d != (codex.Class{}) && strings.EqualFold(lexer.TrimLeadingSeparator(name), d.Name()) {
		return d, true
	}
	return a.cb.Class(name)
}

func (a *Analyzer) referred(class codex.ClassRef) types.Type {
	if original, ok := a.cb.Aliased(class.Name); ok {
		return a.arena.Named(original, class.Late)
	}
	return a.arena.Named(class.Name, class.Late)
}

func (a *Analyzer) declaredClass(at ast.Span) (codex.Class, bool) {
	c, ok := a.file.ClassAt(at)
	if !ok {
		return codex.Class{}, false
	}
	return a.cb.Declared(c), true
}

func (a *Analyzer) declarationHooks(k codex.Class, n ast.Node, members ast.Nodes[ast.Member]) {
	if len(a.hooks.declarations) == 0 {
		return
	}
	a.checkDeclaration(Declaration{Kind: ClassDeclaration, Class: k, Node: n})
	for _, m := range members.All() {
		method, ok := ast.As[ast.Method](m)
		if !ok {
			continue
		}
		if look, ok := k.Method(method.Name().Span().Text(a.src.Text)); ok {
			a.checkDeclaration(Declaration{Kind: MethodDeclaration, Class: k, Member: look.Member(), Node: method.Node()})
		}
	}
}

func (a *Analyzer) method(k, trait codex.Class, m ast.Method) {
	f, s, ok := a.methodEntry(k, trait, m)
	if !ok {
		return
	}
	f.head = bodyHead{params: m.Params(), returnsRef: m.ByRef(), constructs: m.Params().Len() > 0 && constructor(f.member)}
	if !m.Body().IsNil() {
		a.purityTags(f.member, k)
	}
	own := k.Decl().Kind() != symbols.Trait && !m.Body().IsNil()
	if own {
		f.effects = a.methodEffects(k, f.member, m.Body())
	}
	defer a.leaveBody(s)
	if look, ok := k.Method(f.subject.name); ok && !m.Body().IsNil() {
		f.promises = a.methodPromises(look, f.subject)
	}
	constructs := strings.EqualFold(f.subject.name, token.TextConstructor)
	if !constructs && !f.static {
		s.vars.putAll(a.walking.guards)
	}
	a.awaitWrites(f, s)
	if own {
		a.declare(a.methodCallable(k.Name(), f.member.Name()), a.watched(f, m.Body(), s))
	} else {
		a.body(f, m.Body(), s)
	}
	if constructs {
		a.walking.guards = a.constructedBy(k, m.Body(), s, s.appendGuards(a.walking.guards[:0]))
	}
}

func (a *Analyzer) methodEntry(k, trait codex.Class, m ast.Method) (function, *scope, bool) {
	name := m.Name().Span().Text(a.src.Text)
	declaring := k
	look, ok := k.Method(name)
	switch {
	case trait == (codex.Class{}):
	case ok && (look.Member().File() != a.file || look.Member().Span() != m.Span()):
		own, _ := trait.Method(name)
		if look, ok = k.MethodFrom(own.Member()); !ok {
			return function{}, nil, false
		}
		name = look.Name()
	case !ok:
		declaring = trait
		look, ok = trait.Method(name)
	}
	if !ok {
		return function{}, nil, false
	}
	_, _, flags := symbols.Modifiers(m.Modifiers())
	throws := a.inheritedThrows(look)
	f := function{
		subject: subject{class: k.Name(), name: name}, member: look.Member(), throws: throws, voidThrows: declaresVoidThrows(throws), class: k, trait: trait, inClass: true, static: flags&symbols.Static != 0,
		returns: a.memberType(look), pure: a.checkedPure(look.Member(), k), head: bodyHead{returnsRef: m.ByRef()},
	}
	s := a.enterBody()
	switch {
	case f.static:
	case k.Decl().Kind() == symbols.Trait:
		s.set(token.TextThis, certain(a.requiredThis(k.Decl())))
	default:
		s.set(token.TextThis, certain(a.ownType(k, types.This)))
	}
	params := a.lookupParams(declaring, look)
	a.bindParams(params, m.Params(), s)
	a.bindInferred(k, look, params, s)
	f.references = a.referencesOf(params, m.Body())
	return f, s, true
}

func boundAs(flags symbols.Flags) binding {
	if flags&symbols.Variadic != 0 {
		return boundByVariadic
	}
	return boundByParameter
}

func (a *Analyzer) bindParams(params []parameter, nodes ast.Nodes[ast.Param], s *scope) {
	for i, p := range params {
		s.set(p.name, normalized(p.typ, p.native).each(func(t types.Type) types.Type { return a.paramType(t, p.flags) }))
		s.bind(p.name, boundAs(p.flags))
		if p.flags&symbols.ByRef != 0 {
			s.expose(p.name)
		}
		if a.rec != nil && i < nodes.Len() {
			a.definedIn(nodes.At(i).Var(), s)
			a.rec.note(nodes.At(i).ID(), factEnforced, factDocumented, p.enforced)
		}
	}
	a.relateConditionalParams(params, s)
}

func (a *Analyzer) requiredThis(trait codex.ClassLike) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for h := range trait.Inherits() {
		if h.Kind() == codex.InheritRequireExtends || h.Kind() == codex.InheritRequireImplements {
			a.typeBuf = append(a.typeBuf, a.arena.Named(h.Name(), types.This))
		}
	}
	switch len(a.typeBuf) - mark {
	case 0:
		return types.Type{}
	case 1:
		return a.typeBuf[mark]
	}
	return a.arena.Intersection(a.typeBuf[mark:]...)
}

func (a *Analyzer) ownType(k codex.Class, late types.Late) types.Type {
	mark := len(a.typeBuf)
	defer func() { a.typeBuf = a.typeBuf[:mark] }()
	for t := range k.Decl().Templates() {
		a.typeBuf = append(a.typeBuf, a.templateAtom(t, k.Name()))
	}
	if late == types.Static && len(a.typeBuf) > mark {
		return a.arena.StaticOwnTemplates(k.Name(), a.typeBuf[mark:]...)
	}
	return a.arena.Named(k.Name(), late, a.typeBuf[mark:]...)
}

func (a *Analyzer) ownStatics(t types.Type) types.Type {
	if t.IsNil() || !a.fn.inClass || a.fn.class.Decl().NumTemplates() == 0 || a.finalClass(a.fn.class) {
		return t
	}
	return a.arena.Map(t, func(atom types.Type) (types.Type, bool) {
		if atom.Kind() != types.KindNamed || atom.Late() != types.Static || atom.Len() > 0 || !strings.EqualFold(atom.Class(), a.fn.class.Name()) {
			return types.Type{}, false
		}
		return a.ownType(a.fn.class, types.Static), true
	})
}

func (a *Analyzer) body(f function, body ast.Block, s *scope) {
	outer := a.fn
	f.lambdaHeld = len(a.lambdaHeld)
	f.body, f.generator, f.exits, f.declared, f.yields, f.yieldedFrom, f.gotos, f.back, f.statics, f.closures, f.captured, f.capturedByReference, f.capturedKnown, f.creating, f.creatingKnown, f.aliased, f.found = body, generatorUnknown, len(a.exits), types.Type{}, [2]types.Type{}, len(a.flow.yielded), nil, nil, nil, nil, nil, nil, false, false, false, aliasedNames{}, bodyFound{}
	a.fn = f
	if !f.closure {
		frame := a.templates
		defer func() {
			a.leaveTemplates(a.templates)
			a.templates = frame
		}()
		a.templates = a.templatesOf(body, s)
	}
	if !f.closure {
		a.fn.statics = a.staticSites(body)
		a.inferStatics(body, s, a.fn.statics)
	}
	if a.fn.closures = a.closureSites(body.Node(), body.Stmts()); !allResolved(a.fn.closures) {
		a.fn.closures = a.inferClosures(body, s, a.fn.closures)
	}
	statement, voided, finallies := a.flow.statement, a.flow.voided, a.flow.finallies
	a.flow.finallies = 0
	a.walkBody(body, s)
	a.flow.yielded = a.flow.yielded[:f.yieldedFrom]
	a.lambdaHeld = a.lambdaHeld[:f.lambdaHeld]
	a.leaveLast()
	a.fn, a.flow.statement, a.flow.voided, a.flow.finallies = outer, statement, voided, finallies
}

func (a *Analyzer) generator() bool { return a.generatorKind() == generatorYes }

func (a *Analyzer) checksReturns() bool {
	switch a.generatorKind() {
	case generatorNo:
		return true
	case generatorNested:
		return a.fn.closure || a.infersAsPsalm()
	}
	return false
}

func (a *Analyzer) generatorKind() generator {
	if a.fn.generator == generatorUnknown {
		a.fn.generator = generatorNo
		if mayYield(a.fn.body.Span().Text(a.src.Text)) {
			a.fn.generator = generates(a.fn.body.Node())
		}
	}
	return a.fn.generator
}

func mayYield(text string) bool {
	word := token.TextYield
	for i := 0; i+len(word) <= len(text); i++ {
		if token.LowerASCII(text[i]) == word[0] && strings.EqualFold(text[i:i+len(word)], word) {
			return true
		}
	}
	return false
}

func generates(n ast.Node) generator {
	if ast.HasYield(n) {
		return generatorYes
	}
	found := generatorNo
	ast.Walk(n, func(c ast.Node) bool {
		if c.Kind() == ast.KindYield || c.Kind() == ast.KindYieldFrom {
			found = generatorNested
		}
		return found == generatorNo
	})
	return found
}

func isDeclaration(n ast.Node) bool {
	_, ok := symbols.ClassDeclOf(n)
	return ok
}

type docScope struct {
	names     *names.Table
	in        codex.Enclosing
	fn        *function
	arena     *types.Arena
	templates []types.Type
}

func (a *Analyzer) docScope() docScope {
	return docScope{a.src.Names, a.src.In, &a.fn, a.arena, a.fn.templates}
}

func (d docScope) Class(name string, at uint32) string { return d.names.Class(name, at) }

func (d docScope) Imported(name string, at uint32) (string, bool) {
	return d.names.Imported(names.Class, name, at)
}

func (d docScope) Alias(name string) (types.Type, bool) {
	if d.fn.member != (codex.Member{}) {
		if t, ok := d.fn.member.Alias(name); ok {
			return t, true
		}
	}
	if !d.fn.inClass {
		return types.Type{}, false
	}
	decl := d.fn.declaring().Decl()
	if _, ok := decl.Alias(name); !ok {
		return types.Type{}, false
	}
	return d.arena.Alias(decl.Name(), name), true
}

func (d docScope) Template(name string) (types.Type, bool) {
	for _, t := range slices.Backward(d.templates) {
		if t.Name() == name {
			return t, true
		}
	}
	if d.fn.member != (codex.Member{}) {
		for t := range d.fn.member.Templates() {
			if t.Name() == name {
				return d.arena.Template(name, d.fn.templateOwner(), d.arena.Import(t.Bound())), true
			}
		}
	}
	if !d.fn.inClass {
		return types.Type{}, false
	}
	declaring := d.fn.declaring()
	for t := range declaring.Decl().Templates() {
		if t.Name() == name {
			declared := d.arena.Template(name, declaring.Name(), d.arena.Import(t.Bound()))
			if declaring != d.fn.class {
				return d.fn.class.ArgOf(d.arena, declaring.Name(), declared), true
			}
			return declared, true
		}
	}
	return types.Type{}, false
}

func (f *function) templateOwner() string {
	if f.inClass {
		return f.declaring().Name() + token.TextDoubleColon + f.member.Name()
	}
	return f.member.Name()
}

func (f *function) declaring() codex.Class {
	if f.trait != (codex.Class{}) {
		return f.trait
	}
	return f.class
}
func (d docScope) Self() string { return d.in.Self }
func (d docScope) Parent(a *types.Arena) (types.Type, bool) {
	return d.in.ParentType(a)
}

func (a *Analyzer) inlineDoc(st ast.Stmt, s *scope) {
	at, ok := a.tree.DocBefore(st.Span().Start)
	if !ok {
		return
	}
	for doc := range a.tree.DocsBefore(st.Span().Start) {
		a.doc.Parse(a.src.Text, doc)
		if doc == at && ownsDoc(st) {
			a.docErrors()
		}
		a.varTagNames(st, s)
		a.varTags(st)
	}
	for range a.doc.TagsOf(phpdoc.TagThrows) {
		a.throwsAnything()
	}
}

func (a *Analyzer) varTags(st ast.Stmt) {
	mark := len(a.declared)
	a.declared = a.inlineVars(a.declared)
	if st.Kind() != ast.KindConst {
		for _, v := range a.declared[mark:] {
			where := varTagMissingType(v.variable, st.Span())
			a.iterableValues(v.typ, where)
			if a.enabled.has(MissingTypeArguments) {
				a.typeGenerics(v.typ, where)
			}
			a.docClasses(subject{name: whereVarTag}, v.typ, InvalidDocblockTag, st.Span())
			a.typeArguments(v.typ, st.Span())
			a.templateArguments(TemplateArgumentOutOfBound, v.typ, st.Span())
		}
	}
	for i := range a.declared[mark:] {
		tag := &a.declared[mark+i]
		tag.valued = tag.each(a.branches)
	}
}

func ownsDoc(st ast.Stmt) bool {
	switch st.Kind() {
	case ast.KindConst:
		return false
	case ast.KindExprStmt:
		return ast.Narrow[ast.ExprStmt](st).Expr().Kind() == ast.KindAssign
	}
	return true
}

func (a *Analyzer) docErrors() {
	for _, e := range a.doc.Errors {
		a.report(named(InvalidDocblock, e.Span, e.Message))
	}
}

func (a *Analyzer) memberHookDocs(members ast.Nodes[ast.Member]) {
	for _, m := range members.All() {
		switch m.Kind() {
		case ast.KindProperty:
			a.propertyHookDocs(ast.Narrow[ast.Property](m).Hooks())
		case ast.KindMethod:
			for _, p := range ast.Narrow[ast.Method](m).Params().All() {
				a.propertyHookDocs(p.Hooks())
			}
		}
	}
}

func (a *Analyzer) propertyHookDocs(hooks ast.Nodes[ast.PropertyHook]) {
	for _, h := range hooks.All() {
		if doc := h.Doc(); doc != (ast.Span{}) {
			a.doc.Parse(a.src.Text, doc)
			a.docErrors()
		}
	}
}

func (a *Analyzer) inlineVars(out []written) []written {
	typed := 0
	for t := range a.doc.TagsOf(phpdoc.TagVar) {
		if !t.Type.IsNil() {
			typed++
		}
	}
	for t := range a.doc.TagsOf(phpdoc.TagVar) {
		if t.Type.IsNil() {
			continue
		}
		name := t.VariableName(a.src.Text)
		if t.Variable.End == t.Variable.Start && typed != 1 {
			continue
		}
		typ, err := a.arena.FromDoc(t.Type, a.docScope())
		if err != nil {
			continue
		}
		if a.enabled.has(InvalidDocblockTag) {
			a.resolvableTag(phpdoc.TagVar, subject{name: name}, typ, t.Span)
		}
		w := written{variable: name, valued: documented(a.expand(typ))}
		if path := t.PathName(a.src.Text); path != token.TextNone {
			w.variable, w.path = path, true
		}
		out = append(out, w)
	}
	return out
}

func (a *Analyzer) expand(t types.Type) types.Type {
	if t.IsNil() {
		return t
	}
	if e, ok := a.expanded[t]; ok {
		return e
	}
	e := a.arena.Evaluate(a.cb.Expand(a.arena, t))
	if a.infersAsPsalm() {
		e = a.shapesMerged(e)
	}
	e = a.arena.Normalize(e)
	a.expanded[t] = e
	return e
}
