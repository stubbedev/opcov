package analyzer

import (
	"hash/maphash"
	"strings"

	"github.com/stubbedev/phpkit/internal/packed"
	"github.com/stubbedev/phpkit/token"
	"github.com/stubbedev/phpkit/types"
)

const (
	missing          = -1
	firstNameSlots   = 64
	nameSlotsPerName = 2

	untoldPlaces  = token.TextVariablePrefix + token.TextLeftParen
	dynamicMember = pathSeparator + token.TextVariablePrefix
)

type nameSlot struct {
	hash  uint32
	at    int32
	epoch uint32
}

// numbering numbers names in the order they are first asked for. Sought counts
// the names looked up.
type numbering struct {
	names  []string
	slots  []nameSlot
	seed   maphash.Seed
	epoch  uint32
	sought int
}

func newNumbering() numbering {
	return numbering{slots: make([]nameSlot, firstNameSlots), seed: maphash.MakeSeed(), epoch: 1}
}

func (t *numbering) reset() {
	clear(t.names)
	t.names = t.names[:0]
	t.epoch++
	if t.epoch == 0 {
		clear(t.slots)
		t.epoch = 1
	}
}

func (t *numbering) slot(name string) (at, hash uint32) {
	t.sought++
	hash = uint32(maphash.String(t.seed, name))
	mask := uint32(len(t.slots) - 1)
	for at = hash & mask; ; at = (at + 1) & mask {
		if s := &t.slots[at]; s.epoch != t.epoch || s.hash == hash && t.names[s.at] == name {
			return at, hash
		}
	}
}

func (t *numbering) find(name string) int {
	at, _ := t.slot(name)
	if s := t.slots[at]; s.epoch == t.epoch {
		return int(s.at)
	}
	return missing
}

func (t *numbering) number(name string) int {
	at, hash := t.slot(name)
	if s := t.slots[at]; s.epoch == t.epoch {
		return int(s.at)
	}
	n := len(t.names)
	t.names = append(t.names, name)
	t.slots[at] = nameSlot{hash: hash, at: int32(n), epoch: t.epoch}
	if len(t.names)*nameSlotsPerName > len(t.slots) {
		t.grow()
	}
	return n
}

// add numbers a name, and tells whether it had no number yet.
func (t *numbering) add(name string) bool {
	known := len(t.names)
	return t.number(name) == known
}

func (t *numbering) grow() {
	old := t.slots
	t.slots = make([]nameSlot, nameSlotsPerName*len(old))
	mask := uint32(len(t.slots) - 1)
	for _, s := range old {
		if s.epoch != t.epoch {
			continue
		}
		at := s.hash & mask
		for t.slots[at].epoch == t.epoch {
			at = (at + 1) & mask
		}
		t.slots[at] = s
	}
}

// numberLists holds a list of numbers for each of a run of numbers.
type numberLists struct {
	lists   []numberList
	entries []numberEntry
}

type numberList struct {
	head uint32
	size int32
}

type numberEntry struct {
	number int32
	next   uint32
}

func (l *numberLists) reset() { l.lists, l.entries = l.lists[:0], l.entries[:0] }

func (l *numberLists) of(at int) numberList {
	if at >= 0 && at < len(l.lists) {
		return l.lists[at]
	}
	return numberList{}
}

func (l *numberLists) add(to, number int) {
	for len(l.lists) <= to {
		l.lists = append(l.lists, numberList{})
	}
	list := &l.lists[to]
	if list.head != 0 && l.entries[list.head-1].number == int32(number) {
		return
	}
	l.entries = append(l.entries, numberEntry{number: int32(number), next: list.head})
	list.head = uint32(len(l.entries))
	list.size++
}

func (l *numberLists) each(list numberList, visit func(number int)) {
	for at := list.head; at != 0; at = l.entries[at-1].next {
		visit(int(l.entries[at-1].number))
	}
}

// appended adds the list of a number to others.
func (l *numberLists) appended(to []int32, at int) []int32 {
	for entry := l.of(at).head; entry != 0; entry = l.entries[entry-1].next {
		to = append(to, l.entries[entry-1].number)
	}
	return to
}

// nameTable numbers the names the scopes of one body hold, so that every scope
// keeps what it holds of a name at one place.
// mention tells how the facts of a body mention a name: as what they are about, as that or as
// what they tell of, or within a path.
type mention uint8

const (
	asSubject mention = 1 << iota
	asName
	inPath
)

type nameTable struct {
	numbering
	key      []byte
	indexed  int
	places   numbering
	mentions numberLists
	marks    numberLists
	items    numberLists
	calls    numberLists
	sources  numberLists
	linked   numberLists
	statics  []int
	// kept holds the names of what a reference that code outside keeps was written, and states
	// those of the states of a value that a member holds.
	kept   []int
	states []int
	// telling holds, by their numbers, how facts mention the names.
	telling []mention
	// tellsStatics is set once a fact mentions a static property.
	tellsStatics bool
	// readers hold the names that read each of the properties, members the places that
	// end with one, ending the paths that do, which are none of marked names, and untold the
	// names with members that no place tells of.
	properties numbering
	readers    numberLists
	members    numberLists
	ending     numberLists
	placed     int
	untold     []int
	// untraced is set once a path reads an object that may have names that are not known.
	untraced bool
	// exposed is set once code outside of the body may refer to a variable.
	exposed bool
}

func newNameTable() *nameTable {
	return &nameTable{numbering: newNumbering(), places: newNumbering(), properties: newNumbering()}
}

func (t *nameTable) reset() {
	t.numbering.reset()
	t.places.reset()
	t.properties.reset()
	t.readers.reset()
	t.ending.reset()
	t.mentions.reset()
	t.marks.reset()
	t.items.reset()
	t.calls.reset()
	t.sources.reset()
	t.linked.reset()
	t.statics, t.telling, t.kept, t.states = t.statics[:0], t.telling[:0], t.kept[:0], t.states[:0]
	t.members.reset()
	t.untold = t.untold[:0]
	t.indexed, t.placed, t.untraced, t.exposed, t.tellsStatics = 0, 0, false, false, false
}

// labelledKey gives the name of a path under a label, which holds until the next one is built.
func (t *nameTable) labelledKey(label, path string) []byte {
	t.key = append(append(append(t.key[:0], label...), token.TextVariablePrefix...), path...)
	return t.key
}

// place gives the number of the place a key reads, after which mentions, items
// and marks, which are of marked names, hold the names that read it, and calls
// those with a call behind it. It is not ok for a key without a place.
func (t *nameTable) place(key string) (int, bool) {
	read, ok := readPlace(key)
	if !ok {
		return missing, false
	}
	t.index()
	return t.places.find(read), true
}

// index sorts the names numbered since the last time by the places they read.
// Statics hold those that name a class, and readers those that read a property.
func (t *nameTable) index() {
	for ; t.indexed < len(t.names); t.indexed++ {
		name := t.names[t.indexed]
		if strings.Contains(name, token.TextDoubleColon) {
			t.statics = append(t.statics, t.indexed)
		}
		if isKeptKey(name) {
			t.kept = append(t.kept, t.indexed)
		} else if isMemberState(name) {
			t.states = append(t.states, t.indexed)
		}
		for property, rest, more := nextProperty(name); more; property, rest, more = nextProperty(rest) {
			t.readers.add(t.properties.number(property), t.indexed)
		}
		if _, property, ok := splitPropertyPath(name); ok && !isMarked(name) {
			t.ending.add(t.properties.number(property), t.indexed)
		}
		if readsMember(name) && !placesTellMembers(name) {
			t.untold = append(t.untold, t.indexed)
		}
		eachPlace(name, func(place, rest string) {
			at := t.places.number(place)
			if _, item := itemOffset(name, place); item {
				t.items.add(at, t.indexed)
			} else if isMarked(name) {
				t.marks.add(at, t.indexed)
			} else {
				t.mentions.add(at, t.indexed)
			}
			if strings.Contains(rest, token.TextLeftParen) {
				t.calls.add(at, t.indexed)
			}
		})
	}
	for ; t.placed < len(t.places.names); t.placed++ {
		place := t.places.names[t.placed]
		if i := strings.LastIndex(place, pathSeparator); i >= 0 && labelEnd(place, i+len(pathSeparator)) == len(place) {
			t.members.add(t.properties.number(place[i+len(pathSeparator):]), t.placed)
		}
	}
}

// placesTellMembers tells whether each member a name reads is one that a place ends
// with: none is an argument or a method, named at run time or too far behind.
func placesTellMembers(name string) bool {
	if isMarked(name) {
		return !strings.Contains(name, token.TextLeftParen) && !strings.Contains(name, dynamicMember)
	}
	if strings.ContainsAny(name, untoldPlaces) {
		return false
	}
	told := false
	eachStep(name, labelEnd(name, 0), func(_, rest string) { told = told || !readsMember(rest) })
	return told
}

// readingMember visits the names that may read a property or that hold what a method
// gave, and others.
func (t *nameTable) readingMember(property string, visit func(at int)) {
	t.readers.each(t.readers.of(t.properties.find(property)), visit)
	for _, at := range t.untold {
		visit(at)
	}
}

func (t *nameTable) numReadingMember(property string) int {
	return int(t.readers.of(t.properties.find(property)).size) + len(t.untold)
}

// numReading tells how many names read a place.
func (t *nameTable) numReading(place int) int {
	return int(t.mentions.of(place).size + t.marks.of(place).size + t.items.of(place).size)
}

// keyPlace numbers the place whose text is built in the key.
func (t *nameTable) keyPlace() int {
	if at := t.places.find(packed.Text(t.key)); at != missing {
		return at
	}
	return t.places.number(string(t.key))
}

// appendItem adds the item with a key to the key that is built.
func (t *nameTable) appendItem(key types.Type) {
	t.key = append(appendItemText(append(t.key, dimOpen...), key), dimClose...)
}

// link notes that the variable at a number has a link to a source.
func (t *nameTable) link(source string, linked int) {
	at := t.number(source)
	if t.linked.of(at).size == 0 {
		eachPlace(source, func(place, _ string) { t.sources.add(t.places.number(place), at) })
	}
	t.linked.add(at, linked)
}

// tell notes what a fact mentions.
func (t *nameTable) tell(f *fact) {
	t.mention(f.subject, asSubject|asName)
	t.mention(f.variable, asName)
	t.mentionRead(f.subject)
	t.mentionRead(f.variable)
}

func (t *nameTable) mention(name string, as mention) {
	at := t.number(name)
	for len(t.telling) <= at {
		t.telling = append(t.telling, 0)
	}
	t.telling[at] |= as
}

// mentionRead notes the variables that a path starts with or reads on the way.
func (t *nameTable) mentionRead(path string) {
	root := leadingName(path)
	if len(root) == len(path) {
		return
	}
	t.tellsStatics = t.tellsStatics || strings.Contains(path, token.TextDoubleColon)
	t.mention(root, inPath)
	for rest := path; ; {
		_, after, found := strings.Cut(rest, token.TextVariablePrefix)
		if !found {
			return
		}
		t.mention(leadingName(after), inPath)
		rest = after
	}
}

// leadingName gives the name that a path starts with.
func leadingName(path string) string { return path[:labelEnd(path, 0)] }

// tells tells whether there ever was a fact about the name with a number.
func (t *nameTable) tells(at int) bool { return t.mentioned(at, asSubject) }

func (t *nameTable) mentioned(at int, as mention) bool {
	return at < len(t.telling) && t.telling[at]&as != 0
}

// tellsOf tells whether there ever was a fact that mentions a name so.
func (t *nameTable) tellsOf(name string, as mention) bool {
	at := t.find(name)
	return at != missing && t.mentioned(at, as)
}

// tellsReading tells whether there ever was a fact about a path that may lie under a key or
// read what the key names.
func (t *nameTable) tellsReading(key string) bool {
	root := leadingName(key)
	return root == token.TextNone || strings.Contains(key, token.TextDoubleColon) || t.tellsOf(root, inPath)
}

// spellings visits the numbers of the paths to one item of a container.
func (t *nameTable) spellings(container, offset string, visit func(at int)) {
	for _, quote := range [...]string{token.TextNone, string(rune(token.CharSingleQuote)), string(rune(token.CharDoubleQuote))} {
		t.key = append(append(append(t.key[:0], container...), dimOpen...), quote...)
		t.key = append(append(append(t.key, offset...), quote...), dimClose...)
		if at := t.find(packed.Text(t.key)); at != missing {
			visit(at)
		}
	}
}
