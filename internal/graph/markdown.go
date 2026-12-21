package graph

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/opcov/internal/consumers"
	"github.com/stubbedev/opcov/internal/markdown"
	"github.com/stubbedev/opcov/internal/routes"
	"github.com/stubbedev/opcov/internal/target"
)

const (
	shownItems       = 50
	unknownCell      = "-"
	globalNamespace  = "(global)"
	rootDirectory    = "."
	namespaceSep     = `\`
	directorySep     = "/"
	placeCommit      = "{commit}"
	placePath        = "{path}"
	placeFirst       = "{first}"
	placeLast        = "{last}"
	riskLevel        = "####"
	sectionLevel     = "###"
	byNameSuffix     = ", by name"
	pathSafeBytes    = "-._~/"
	explainedStops   = "These callers are outside the diff, and their call resolved on the base but not on the head."
	explainedStarts  = "These callers are outside the diff, and their call resolves to this member only on the head."
	explainedCallers = "These callers are outside the diff and call a member whose declaration changed."
	explainedNamed   = "The source does not decide whether the framework makes these uses of changed members, so they are not proven."
	explainedUntyped = "Their receiver's type or member's name is unknown, so these uses of a changed member's name are no consumers."
	explainedBroken  = "The route table lists these routes, but the head has no method for their action or middleware."
	explainedTested  = "The baseline report records no test that ran these members on the base."
	explainedEntries = "The framework or a test runner enters these members; depth 0 is changed code."
	explainedSpaces  = "The unchanged members and scripts that use the change, per namespace, with how many a chain of typed calls connects to it."
	outsideFunction  = "code outside any function"
)

var nodeChangeShown = [nodeChangeCount]string{
	Added:             "added",
	Removed:           "removed",
	SignatureChanged:  "signature changed",
	BodyChanged:       "body changed",
	FormattingChanged: "formatting only",
	Unchanged:         "unchanged",
}

type Links struct {
	Template string
	Base     string
	Head     string
}

func encodedPath(path string) string {
	var b strings.Builder
	for i := range len(path) {
		c := path[i]
		if 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || strings.IndexByte(pathSafeBytes, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		fmt.Fprintf(&b, "%%%02X", c)
	}
	return b.String()
}

func (l Links) url(commit string, at Location) string {
	return strings.NewReplacer(
		placeCommit, commit,
		placePath, encodedPath(at.Path),
		placeFirst, strconv.FormatUint(uint64(at.First), 10),
		placeLast, strconv.FormatUint(uint64(at.Last), 10),
	).Replace(l.Template)
}

func (l Links) of(n Node) (string, bool) {
	if n.Head != nil {
		return l.url(l.Head, *n.Head), true
	}
	if n.Base != nil {
		return l.url(l.Base, *n.Base), true
	}
	return "", false
}

func namespaceOf(id NodeID) string {
	if id.isScript() {
		if directory, _, ok := strings.CutLast(id.script, directorySep); ok {
			return directory
		}
		return rootDirectory
	}
	owner := cmp.Or(id.member.Class, id.member.Member)
	if space, _, ok := strings.CutLast(owner, namespaceSep); ok {
		return space
	}
	return globalNamespace
}

type renderer struct {
	out   *bufio.Writer
	links *Links
	nodes map[NodeID]Node
}

func (r renderer) member(id NodeID) string {
	shown := markdown.Code(id.String())
	n, ok := r.nodes[id]
	if r.links == nil || !ok {
		return shown
	}
	if address, ok := r.links.of(n); ok {
		return "[" + shown + "](" + address + ")"
	}
	return shown
}

func (r renderer) link(l Link) string {
	via := ""
	if l.Via != nil {
		via = " via " + markdown.Code(*l.Via)
	}
	return r.member(l.From) + " → " + r.member(l.To) + via
}

func list[T any](out io.Writer, level, title, explained string, items []T, line func(T) string) {
	if len(items) == 0 {
		return
	}
	fmt.Fprintf(out, "%s %s (%d)\n\n%s\n\n", level, title, len(items), explained)
	for _, item := range items[:min(len(items), shownItems)] {
		fmt.Fprintf(out, "- %s\n", line(item))
	}
	if more := len(items) - shownItems; more > 0 {
		fmt.Fprintf(out, "- and %d more\n", more)
	}
	fmt.Fprintln(out)
}

func impactKey(n Node) []int {
	if n.Impact == nil {
		return []int{0, 0, 0}
	}
	return []int{n.Impact.EntryPoints, n.Impact.ProvenCallers, n.Impact.Callers}
}

func (g *Graph) changedNodes() []Node {
	var changed []Node
	for _, n := range g.Nodes {
		if n.Depth == 0 {
			changed = append(changed, n)
		}
	}
	slices.SortStableFunc(changed, func(a, b Node) int {
		return cmp.Or(slices.Compare(impactKey(b), impactKey(a)), a.ID.compare(b.ID))
	})
	return changed
}

func (g *Graph) headline(out io.Writer) {
	counts := map[string]int{}
	total, unchanged := 0, 0
	for _, n := range g.Nodes {
		if n.Change == Unchanged {
			unchanged++
		}
		if n.Depth == 0 {
			counts[nodeChangeShown[n.Change]]++
			total++
		}
	}
	var counted []string
	for _, change := range slices.Sorted(maps.Keys(counts)) {
		counted = append(counted, fmt.Sprintf("%d %s", counts[change], change))
	}
	fmt.Fprintf(out, "## Change review\n\n%d changed members (%s); %d unchanged members and scripts use them within depth %d.\n\n",
		total, markdown.List(counted), unchanged, g.Depth)
}

func (risks Risks) count() int {
	count := len(risks.StopsResolving) + len(risks.StartsResolving) + len(risks.UntouchedSignatureCallers) +
		len(risks.UnprovenUses) + len(risks.UntypedUses) + len(risks.BrokenRoutes)
	if risks.Untested != nil {
		count += len(*risks.Untested)
	}
	return count
}

func untypedLine(u consumers.UnresolvedUse) string {
	in := outsideFunction
	if u.Member != "" {
		in = markdown.Code(u.Member)
	}
	return fmt.Sprintf("%s in %s uses %s: %s", markdown.Code(fmt.Sprintf("%s:%d", u.Path, u.Line)), in, markdown.Code(u.Target), u.Reason.Describe())
}

func brokenLine(b routes.BrokenRoute) string {
	return fmt.Sprintf("%s %s → %s (%s)", markdown.List(b.Route.Methods), markdown.Code(b.Route.URI), markdown.Code(b.Method), b.Runs)
}

func (g *Graph) riskSections(r renderer) {
	risks := g.Risks
	fmt.Fprint(r.out, sectionLevel+" Risks\n\n")
	if risks.count() == 0 {
		fmt.Fprint(r.out, "None found.\n\n")
		return
	}
	list(r.out, riskLevel, "Untouched code that stops reaching a member", explainedStops, risks.StopsResolving, r.link)
	list(r.out, riskLevel, "Untouched code that now reaches a member", explainedStarts, risks.StartsResolving, r.link)
	list(r.out, riskLevel, "Untouched callers of changed signatures", explainedCallers, risks.UntouchedSignatureCallers, r.link)
	list(r.out, riskLevel, "Uses matched by name only", explainedNamed, risks.UnprovenUses, r.link)
	list(r.out, riskLevel, "Uses opcov could not type", explainedUntyped, risks.UntypedUses, untypedLine)
	list(r.out, riskLevel, "Routes whose method is gone", explainedBroken, risks.BrokenRoutes, brokenLine)
	if risks.Untested != nil {
		list(r.out, riskLevel, "Members no baseline test reached", explainedTested, *risks.Untested, r.member)
	}
}

func (g *Graph) changedTable(r renderer) {
	changed := g.changedNodes()
	measured := g.Risks.Untested != nil
	fmt.Fprint(r.out, sectionLevel+" Changed members, by impact\n\n")
	if measured {
		fmt.Fprint(r.out, "| Member | Change | Callers (proven) | Entry points | Coverage at base | Tests |\n| --- | --- | --- | --- | --- | --- |\n")
	} else {
		fmt.Fprint(r.out, "| Member | Change | Callers (proven) | Entry points |\n| --- | --- | --- | --- |\n")
	}
	for _, n := range changed[:min(len(changed), shownItems)] {
		callers, entryPoints := unknownCell, unknownCell
		if n.Impact != nil {
			callers = fmt.Sprintf("%d (%d)", n.Impact.Callers, n.Impact.ProvenCallers)
			entryPoints = strconv.Itoa(n.Impact.EntryPoints)
		}
		measurement := ""
		if measured {
			covered, tests := unknownCell, unknownCell
			if n.Coverage != nil {
				covered, tests = n.Coverage.shown()
			}
			measurement = fmt.Sprintf(" %s | %s |", covered, tests)
		}
		fmt.Fprintf(r.out, "| %s | %s | %s | %s |%s\n", markdown.Cell(r.member(n.ID)), nodeChangeShown[n.Change], callers, entryPoints, measurement)
	}
	if more := len(changed) - shownItems; more > 0 {
		fmt.Fprintf(r.out, "\nand %d more changed members.\n", more)
	}
	fmt.Fprintln(r.out)
}

type entered struct {
	node  Node
	point consumers.EntryPoint
}

func (g *Graph) entrySection(r renderer) {
	var all []entered
	for _, n := range g.Nodes {
		for _, point := range n.Entries {
			all = append(all, entered{n, point})
		}
	}
	list(r.out, sectionLevel, "Entry points the change reaches", explainedEntries, all, func(e entered) string {
		proven := ""
		if e.node.Resolution != target.Typed {
			proven = byNameSuffix
		}
		return fmt.Sprintf("%s at %s (depth %d%s)", e.point.Describe(), r.member(e.node.ID), e.node.Depth, proven)
	})
}

type namespaceCount struct {
	space         string
	all, provenly int
}

func (g *Graph) namespaceSection(r renderer) {
	counts := map[string]*namespaceCount{}
	for _, n := range g.Nodes {
		if n.Change != Unchanged {
			continue
		}
		space := namespaceOf(n.ID)
		c, ok := counts[space]
		if !ok {
			c = &namespaceCount{space: space}
			counts[space] = c
		}
		c.all++
		if n.Resolution == target.Typed {
			c.provenly++
		}
	}
	folded := make([]namespaceCount, 0, len(counts))
	for _, c := range counts {
		folded = append(folded, *c)
	}
	slices.SortFunc(folded, func(a, b namespaceCount) int { return cmp.Or(cmp.Compare(b.all, a.all), cmp.Compare(a.space, b.space)) })
	list(r.out, sectionLevel, "Unchanged callers by namespace", explainedSpaces, folded, func(c namespaceCount) string {
		return fmt.Sprintf("%s: %d (%d proven)", markdown.Code(c.space), c.all, c.provenly)
	})
}

func (g *Graph) RenderMarkdown(out io.Writer, links *Links) error {
	buffered := bufio.NewWriter(out)
	nodes := make(map[NodeID]Node, len(g.Nodes))
	for _, n := range g.Nodes {
		nodes[n.ID] = n
	}
	r := renderer{out: buffered, links: links, nodes: nodes}
	g.headline(buffered)
	g.riskSections(r)
	g.changedTable(r)
	g.entrySection(r)
	g.namespaceSection(r)
	return buffered.Flush()
}

type Format uint8

const (
	JSON Format = iota
	Markdown
)

func (g *Graph) Render(out io.Writer, format Format, links *Links) error {
	if format == Markdown {
		return g.RenderMarkdown(out, links)
	}
	buffered := bufio.NewWriter(out)
	encoder := json.NewEncoder(buffered)
	encoder.SetEscapeHTML(false)
	return errors.Join(encoder.Encode(g), buffered.Flush())
}
