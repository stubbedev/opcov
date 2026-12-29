package analyzer

import "github.com/stubbedev/phpkit/codex"

// Ask is what code of a file asks another file for.
type Ask uint8

const (
	// AskWhatBodiesDo asks for what codex.Member.Body gives.
	AskWhatBodiesDo Ask = iota
	// AskBodies asks for the bodies themselves, or for what is inferred from them.
	AskBodies
)

type fileAsk struct {
	by, of *codex.File
	ask    Ask
}

// asks tells Config.Asked what each file asks another one for, once for each file that
// is analysed. Own are where to keep what that file asks the codebase for.
type asks struct {
	own  *codex.Asks
	tell func(by, of string, ask Ask)
	told map[fileAsk]struct{}
}

func (a *Analyzer) ask(of *codex.File, ask Ask) {
	if a.asks.tell == nil || of == a.file {
		return
	}
	asked := fileAsk{by: a.file, of: of, ask: ask}
	if _, told := a.asks.told[asked]; told {
		return
	}
	a.asks.told[asked] = struct{}{}
	a.asks.tell(a.file.Path(), of.Path(), ask)
}

// ReadsBodies and ReadsMembers make the analyzer a codex.Reader.
func (a *Analyzer) ReadsBodies(of *codex.File) { a.ask(of, AskWhatBodiesDo) }

func (a *Analyzer) ReadsMembers(of codex.ClassLike, members int) {
	a.siblingsRead += members
	a.cb.ReadsMembers(of, members)
}

// noteIn has what the analyzer asks the codebase for from now on kept in the asks, which are
// those of the file whose code it reads.
func (a *Analyzer) noteIn(asks *codex.Asks) {
	if a.asks.tell != nil {
		a.cb.Keep(asks)
	}
}

// consult has an analyzer that infers for another one share its view of the codebase, as what
// each reads of that notes for whom the view is asked.
func (a *Analyzer) consult(cb *codex.Codebase) {
	if a.cb == cb {
		return
	}
	a.cb, a.cases.cb = cb, cb
	a.check.Consult(cb)
	a.arena.Consult(cb)
	a.recording.staged.Consult(cb)
}

// notingIn is noteIn until the function that it gives is called.
func (a *Analyzer) notingIn(asks *codex.Asks) func() {
	outer := a.cb.Kept()
	a.noteIn(asks)
	return func() { a.noteIn(outer) }
}
