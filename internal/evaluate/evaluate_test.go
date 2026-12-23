package evaluate

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	"github.com/stubbedev/phpkit/ast"
	"github.com/stubbedev/phpkit/types"

	"github.com/stubbedev/opcov/internal/index"
)

const (
	fixture     = "../../testdata/projects/project"
	subjectPath = "app/Subject.php"
	subject     = `App\Subject`
	wideItems   = 100
	subjectPHP  = `<?php

namespace App;

class Kept
{
    const NAME = 'kept';
    const WIDE = [%s];
    public static $wide = self::WIDE;
    public static $shared = 'shared';
}

class Subject
{
    protected $held = ['first'];

    public function run($given = 'default')
    {
        %s
    }

    private function named($value, $other = 'other') { return [$value, $other]; }
    private function fills(&$filled) { $filled = 'filled'; }
    private function holds() { $this->held[] = 'held'; }
}
`
)

func shown(p Possible) string {
	texts := make([]string, len(p.Values()))
	for i, v := range p.Values() {
		switch v.Kind {
		case Null:
			texts[i] = "null"
		case Bool:
			texts[i] = strconv.FormatBool(p.HasBool(true))
		case Int:
			texts[i] = strconv.FormatInt(v.Int, 10)
		case Text:
			texts[i] = strconv.Quote(v.Text)
		case Array:
			entries := make([]string, len(v.Entries))
			for at, e := range v.Entries {
				entries[at] = shown(e.Key.Value()) + ": " + shown(e.Value)
			}
			texts[i] = "[" + strings.Join(entries, ", ") + "]"
		case Object:
			texts[i] = v.Class
		case Dispatcher:
			texts[i] = "dispatcher"
		case Closure:
			texts[i] = "closure"
		case Method:
			texts[i] = v.Class + "::" + v.Method
		case Function:
			texts[i] = v.Method
		case Unknown:
			texts[i] = "unknown"
		}
	}
	return strings.Join(texts, " | ")
}

func evaluated(t *testing.T, body string, given ...Possible) string {
	t.Helper()
	p, err := index.Open(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if p, err = p.Overlaid(map[string]index.Overlaid{subjectPath: index.Contents([]byte(fmt.Sprintf(subjectPHP, strings.Repeat("self::NAME, ", wideItems), body)))}); err != nil {
		t.Fatal(err)
	}
	x, err := index.Build(p, index.NewScans(nil))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := x.Close(); err != nil {
			t.Error(err)
		}
	})
	e := New(Context{
		Hierarchy: x.Hierarchy(), App: "/project/app", Base: "/project",
		Parsed:  func(string) (*index.Source, bool) { return x.Source(subjectPath) },
		Inspect: func(*index.Source) TypeOf { return func(ast.Expr) types.Type { return types.Type{} } },
	})
	returned, ok := e.Call(subject, "run", given...)
	if !ok {
		t.Fatal("run() was not evaluated")
	}
	return shown(returned)
}

func TestAMethodReturnsEveryValueItsPathsLeave(t *testing.T) {
	for _, c := range []struct{ name, body, want string }{
		{"match", `return match ($given) { 'a' => 'first', default => 'second' };`, `"first" | "second"`},
		{"a match arm that throws", `return match ($given) { 'a' => 'first', default => throw new \Exception() };`, `"first"`},
		{"switch falls through", `$found = 'none'; switch (rand()) { case 1: $found = 'one'; case 2: $found .= '!'; break; default: $found = 'other'; } return $found;`, `"none!" | "one!" | "other"`},
		{"try", `$found = 'tried'; try { $found = 'done'; } catch (\Exception $e) { $found = 'caught'; } finally { $last = 'last'; } return [$found, $last];`, `[0: "caught" | "done", 1: "last"]`},
		{"ternary", `return rand() ? 'yes' : 'no';`, `"no" | "yes"`},
		{"a decided ternary", `return is_string($given) ? 'text' : 'other';`, `"text"`},
		{"a negated check", `return ! is_array($given) ? 'text' : 'array';`, `"text"`},
		{"coalesce over a set value", `$set = 'set'; return $set ?? 'fallback';`, `"set"`},
		{"coalesce over null", `$unset = null; return $unset ?? 'fallback';`, `"fallback"`},
		{"concatenation", `return 'a' . 'b' . 1;`, `"ab1"`},
		{"spread", `$rest = ['b', 'c']; return ['a', ...$rest];`, `[0: "a", 1: "b", 2: "c"]`},
		{"destructuring", `[$first, 'key' => $second] = [0 => 'a', 'key' => 'b']; return $second . $first;`, `"ba"`},
		{"a nested write", `$map = []; $map['a']['b'] = 'c'; return $map;`, `["a": ["b": "c"]]`},
		{"static property", `return Kept::$shared;`, `"shared"`},
		{"class constant", `return [Kept::NAME, Kept::class];`, `[0: "kept", 1: "App\\Kept"]`},
		{"an object's class", `return get_class(new Kept());`, `"App\\Kept"`},
		{"default arguments", `return $this->named('value');`, `[0: "value", 1: "other"]`},
		{"named arguments", `return $this->named(other: 'b', value: 'a');`, `[0: "a", 1: "b"]`},
		{"a property a helper writes", `$this->holds(); return $this->held;`, `[0: "first", 1: "held"]`},
		{"a variable lent by reference", `$filled = 'before'; $this->fills($filled); return $filled;`, `"before" | unknown`},
		{"an incremented variable", `$count = 1; $count++; return $count;`, `1 | unknown`},
		{"array functions", `return [array_keys(['a' => 1]), array_values(['a' => 'b']), array_combine(['k'], ['v']), array_fill_keys(['x', 'y'], 'z'), implode('-', ['l', 'r'])];`, `[0: [0: "a"], 1: [0: "b"], 2: ["k": "v"], 3: ["x": "z", "y": "z"], 4: "l-r"]`},
		{"merged arrays", `return [array_merge(['a'], ['b']), array_replace(['a'], ['b'])];`, `[0: [0: "a", 1: "b"], 1: [0: "a" | "b"]]`},
		{"pushed values", `$list = ['a']; array_push($list, 'b', 'c'); return $list;`, `[0: "a", 1: "b", 2: "c"]`},
		{"paths", `return [app_path('Listeners'), base_path()];`, `[0: "/project/app/Listeners", 1: "/project"]`},
		{"callables", `return [$this->named(...), strtolower(...), fn () => null];`, `[0: App\Subject::named, 1: strtolower, 2: closure]`},
		{"the dispatcher", `return app('events');`, `dispatcher`},
		{"a value only its type tells", `return config('a');`, `unknown`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := evaluated(t, c.body); got != c.want {
				t.Errorf("%s\n got %s\nwant %s", c.body, got, c.want)
			}
		})
	}
}

func TestADeclaredArrayOfAnyWidthKeepsItsEntries(t *testing.T) {
	entries := make([]string, wideItems)
	for i := range entries {
		entries[i] = fmt.Sprintf(`%d: "kept"`, i)
	}
	want := "[" + strings.Join(entries, ", ") + "]"
	for _, declared := range []string{"Kept::WIDE", "Kept::$wide"} {
		if got := evaluated(t, "return "+declared+";"); got != want {
			t.Errorf("%s is %s, want %s", declared, got, want)
		}
	}
}

func TestAMethodSeesTheArgumentsOfItsCall(t *testing.T) {
	const body = `return [$given];`
	for want, given := range map[string][]Possible{`[0: "default"]`: nil, `[0: "a" | "b"]`: {TextOf("a").Or(TextOf("b"))}} {
		if got := evaluated(t, body, given...); got != want {
			t.Errorf("got %s, want %s", got, want)
		}
	}
}

func TestASetTooLargeToFollowIsUnknown(t *testing.T) {
	arms := make([]string, alternatives+1)
	for i := range arms {
		arms[i] = fmt.Sprintf("%d => ['key%d' => 'value']", i, i)
	}
	for _, c := range []struct{ name, body, want string }{
		{"appends under every pair of keys", `$map = []; foreach (['a', 'b', 'c', 'd'] as $i) { foreach (['k', 'l', 'm', 'n'] as $j) { if (rand()) { $map[$i][$j][] = $i . $j; } } } return $map;`, `unknown`},
		{"writes under keys in either order", `$map = []; foreach (['a', 'b', 'c'] as $i) { foreach (['k', 'l', 'm'] as $j) { foreach (['x', 'y'] as $k) { if (rand()) { $map[$i][$j][$k] = $i; } else { $map[$j][$i][] = $k; } } } } return $map;`, `unknown`},
		{"a key only some of many arrays hold", `$map = match (rand()) { ` + strings.Join(arms, ", ") + ` }; return $map['key0'];`, `"value" | unknown`},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := evaluated(t, c.body); got != c.want {
				t.Errorf("%s\n got %s\nwant %s", c.body, got, c.want)
			}
		})
	}
}
