package consumers_test

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stubbedev/opcov/internal/index"
	"github.com/stubbedev/opcov/internal/target"
)

func TestATemplateNamingAnAuthDriverIsSearched(t *testing.T) {
	const limit = 30 * time.Second
	project, err := index.Open(filepath.Join(fixtures, "inferred_receivers"))
	if err != nil {
		t.Fatal(err)
	}
	project, err = project.Overlaid(map[string]index.Overlaid{
		"app/Uses/Shown.php":                index.Contents([]byte("<?php\n\nnamespace App\\Uses;\n\nclass Shown\n{\n    public function show()\n    {\n        return view('account', ['user' => auth()->user()]);\n    }\n}\n")),
		"resources/views/account.blade.php": index.Contents([]byte("{{ auth()->user()->name }} may extend this provider\n")),
	})
	if err != nil {
		t.Fatal(err)
	}
	s := searcher(t, project)
	named, err := target.Parse(`method App\Models\User::name`)
	if err != nil {
		t.Fatal(err)
	}
	request := target.Request{Targets: []target.Target{named}}
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Warm()
		s.Uses(request)
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("the search still waits after %s: the views and the guards wait for each other", limit)
	}
}
