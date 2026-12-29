package analyzer

import (
	"bufio"
	"cmp"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

type baselineKey struct {
	path    string
	code    Code
	message string
}

// Baseline counts the issues that are known, by file, code and message, so that only others are
// reported.
type Baseline struct {
	counts map[baselineKey]int
}

const (
	baselineLine      = "%d %s %s %s\n"
	baselineSpace     = " "
	errBaselineLine   = "line %d of the baseline: want %q, got %q"
	errBaselineCount  = "line %d of the baseline: count %q: %w"
	errBaselineCode   = "line %d of the baseline: unknown code %q"
	errBaselineQuoted = "line %d of the baseline: %s: %w"
	errBaselineWrite  = "writing the baseline: %w"
	errBaselineRead   = "reading the baseline: %w"
	baselineLayout    = `count code "path" "message"`
	baselinePathName  = "path"
	baselineMsgName   = "message"
)

// Add accepts the issues of a file: as many of each code and message as there are.
func (b *Baseline) Add(path string, issues []Issue) {
	if b.counts == nil {
		b.counts = map[baselineKey]int{}
	}
	for _, i := range issues {
		b.counts[baselineKey{path, i.Code, i.Message()}]++
	}
}

// Filter gives the issues of a file that go beyond what was accepted for it.
func (b *Baseline) Filter(path string, issues []Issue) []Issue {
	if len(b.counts) == 0 {
		return issues
	}
	var used map[baselineKey]int
	kept := make([]Issue, 0, len(issues))
	for _, i := range issues {
		key := baselineKey{path, i.Code, i.Message()}
		if allowed := b.counts[key]; used[key] < allowed {
			if used == nil {
				used = map[baselineKey]int{}
			}
			used[key]++
			continue
		}
		kept = append(kept, i)
	}
	return kept
}

// WriteTo writes the baseline as sorted text, which ReadBaseline reads.
func (b *Baseline) WriteTo(w io.Writer) (int64, error) {
	keys := slices.SortedFunc(maps.Keys(b.counts), func(x, y baselineKey) int {
		return cmp.Or(cmp.Compare(x.path, y.path), cmp.Compare(x.code, y.code), cmp.Compare(x.message, y.message))
	})
	bw := bufio.NewWriter(w)
	var written int64
	for _, k := range keys {
		n, err := fmt.Fprintf(bw, baselineLine, b.counts[k], k.code, strconv.Quote(k.path), strconv.Quote(k.message))
		written += int64(n)
		if err != nil {
			return written, fmt.Errorf(errBaselineWrite, err)
		}
	}
	if err := bw.Flush(); err != nil {
		return written, fmt.Errorf(errBaselineWrite, err)
	}
	return written, nil
}

// ReadBaseline reads what Baseline.WriteTo wrote.
func ReadBaseline(r io.Reader) (Baseline, error) {
	b := Baseline{counts: map[baselineKey]int{}}
	lines := bufio.NewScanner(r)
	for n := 1; lines.Scan(); n++ {
		key, count, err := parseBaselineLine(n, lines.Text())
		if err != nil {
			return Baseline{}, err
		}
		b.counts[key] += count
	}
	if err := lines.Err(); err != nil {
		return Baseline{}, fmt.Errorf(errBaselineRead, err)
	}
	return b, nil
}

func parseBaselineLine(n int, line string) (baselineKey, int, error) {
	countText, rest, ok := strings.Cut(line, baselineSpace)
	codeText, rest, ok2 := strings.Cut(rest, baselineSpace)
	if !ok || !ok2 {
		return baselineKey{}, 0, fmt.Errorf(errBaselineLine, n, baselineLayout, line)
	}
	count, err := strconv.Atoi(countText)
	if err != nil {
		return baselineKey{}, 0, fmt.Errorf(errBaselineCount, n, countText, err)
	}
	code, ok := ParseCode(codeText)
	if !ok {
		return baselineKey{}, 0, fmt.Errorf(errBaselineCode, n, codeText)
	}
	path, rest, err := unquoteField(rest)
	if err != nil {
		return baselineKey{}, 0, fmt.Errorf(errBaselineQuoted, n, baselinePathName, err)
	}
	message, rest, err := unquoteField(strings.TrimPrefix(rest, baselineSpace))
	if err != nil {
		return baselineKey{}, 0, fmt.Errorf(errBaselineQuoted, n, baselineMsgName, err)
	}
	if rest != token.TextNone {
		return baselineKey{}, 0, fmt.Errorf(errBaselineLine, n, baselineLayout, line)
	}
	return baselineKey{path, code, message}, count, nil
}

func unquoteField(s string) (string, string, error) {
	quoted, err := strconv.QuotedPrefix(s)
	if err != nil {
		return token.TextNone, s, err
	}
	value, err := strconv.Unquote(quoted)
	return value, s[len(quoted):], err
}
