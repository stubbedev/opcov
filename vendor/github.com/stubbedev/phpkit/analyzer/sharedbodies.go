package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/codex"
)

// followedBody is what a body does with what it is given. Where it leads to bodies that call each
// other, what is found of these depends on which of them was met first: it is not shared then,
// and each file finds it for itself.
type followedBody struct {
	given  *givenValues
	shared bool
	from   *codex.File
}

// followers follow bodies for the analyzers that report the same with the same strictness.
type followers struct {
	known map[followedKey]followedBody
	spare []*Analyzer
}

type followersKey struct {
	strict  Strictness
	enabled codeSet
}

// bodyChain is the bodies that are followed, each one for the one before. It is broken once one
// of them turned out to depend on where it began.
type bodyChain struct {
	open   []followedKey
	broken bool
}

func (i *Inferences) followersOf(key followersKey) *followers {
	f, ok := i.followers[key]
	if !ok {
		f = &followers{known: map[followedKey]followedBody{}}
		i.followers[key] = f
	}
	return f
}

func (i *Inferences) forgetFollowed(changed func(path string) bool) {
	for _, f := range i.followers {
		f.spare = nil
		for key, body := range f.known {
			if changed(body.from.Path()) {
				delete(f.known, key)
			}
		}
	}
}

func (a *Analyzer) followersKey() followersKey { return followersKey{a.strict, a.enabled} }

func (a *Analyzer) followedAs(key followedKey) (followedBody, bool) {
	i := a.inferences()
	i.lock.Lock()
	defer i.lock.Unlock()
	body, ok := i.followersOf(a.followersKey()).known[key]
	return body, ok
}

func (a *Analyzer) keepFollowed(key followedKey, body followedBody) {
	i := a.inferences()
	i.lock.Lock()
	defer i.lock.Unlock()
	i.followersOf(a.followersKey()).known[key] = body
}

// sharesBodies tells whether a body is followed for all files. One is not for an inference,
// which may wait for what the body asks.
func (a *Analyzer) sharesBodies() bool {
	return a.sharesFindings() && a.inferred.chain == nil
}

// followShared follows a body for all files with an analyzer that knows of nothing else, so
// that what it finds is the same whoever asks. It gives nothing where that cannot be.
func (a *Analyzer) followShared(key followedKey, d declared) (*givenValues, bool) {
	if a.following == nil {
		a.following = &bodyChain{}
		defer func() { a.following = nil }()
	}
	chain := a.following
	if at := slices.Index(chain.open, key); at >= 0 {
		chain.broken = chain.broken || at < len(chain.open)-1
		return &givenValues{}, true
	}
	if chain.broken {
		return &givenValues{}, true
	}
	body, known := a.followedAs(key)
	if !known {
		body = a.followWith(chain, key, d)
	}
	if body.shared {
		return body.given, true
	}
	chain.broken = true
	return &givenValues{}, len(chain.open) > 0
}

func (a *Analyzer) followWith(chain *bodyChain, key followedKey, d declared) followedBody {
	in := a.fileInput(d.member.File())
	reader := a.borrowFollower()
	defer a.giveFollowerBack(reader)
	defer a.notingIn(in.Asks)()
	chain.open = append(chain.open, key)
	reader.following = chain
	reader.arena.Reset()
	reader.begin(in)
	body := followedBody{given: reader.followGiven(d).apart(), from: d.member.File()}
	chain.open = chain.open[:len(chain.open)-1]
	body.shared = !chain.broken
	a.codeSearched, reader.codeSearched = a.codeSearched+reader.codeSearched, 0
	a.keepFollowed(key, body)
	return body
}

// apart gives the values with names that outlast the arena of who followed the body.
func (g *givenValues) apart() *givenValues {
	if g != nil {
		for i := range g.all {
			g.all[i].name = strings.Clone(g.all[i].name)
		}
	}
	return g
}

func (a *Analyzer) borrowFollower() *Analyzer {
	i := a.inferences()
	i.lock.Lock()
	f := i.followersOf(a.followersKey())
	n := len(f.spare)
	if n == 0 {
		i.lock.Unlock()
		reader := New(a.cb, Config{Strict: a.strict, Features: a.features, Extenders: a.extenders, Analysed: a.analysed, Load: a.load, Asked: a.asks.tell, Inferences: i})
		reader.enabled = a.enabled
		reader.consult(a.cb)
		return reader
	}
	defer i.lock.Unlock()
	reader := f.spare[n-1]
	f.spare = f.spare[:n-1]
	reader.consult(a.cb)
	return reader
}

func (a *Analyzer) giveFollowerBack(reader *Analyzer) {
	reader.leaveFile()
	reader.following = nil
	i := a.inferences()
	i.lock.Lock()
	defer i.lock.Unlock()
	f := i.followersOf(a.followersKey())
	f.spare = append(f.spare, reader)
}
