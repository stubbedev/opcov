# memory-go dev tasks.

# List all recipes with their descriptions.
default:
    @just --list

# Run every release gate in order: vet, lint, test, test-unchecked, test-32bit, race, build.
check: vet lint test test-unchecked test-32bit race build

# Static analysis of every package with go vet.
vet:
    go vet ./...

# Lint every package, with and without the guards; settings live in .golangci.yml.
lint:
    golangci-lint run
    golangci-lint run --build-tags memory_unchecked

# Run the test suite for every package.
test:
    go test ./...

# Run the test suite with the misuse guards compiled out.
test-unchecked:
    go vet -tags memory_unchecked ./...
    go test -tags memory_unchecked ./...

# Run the test suite as a 32-bit program, which amd64 Linux can execute directly.
test-32bit:
    CGO_ENABLED=0 GOARCH=386 go test ./...

# Run the test suite under the race detector, which needs cgo.
race:
    CGO_ENABLED=1 go test -race ./...

# Compile-check every package; the output is discarded.
build:
    go build -o /dev/null ./...

# Fuzz every allocator and container against its model for the given time each.
fuzz time="30s":
    go test . -run='^$' -fuzz='^FuzzLocal$' -fuzztime={{time}} -fuzzminimizetime=5x
    go test . -run='^$' -fuzz='^FuzzShared$' -fuzztime={{time}} -fuzzminimizetime=5x
    go test . -run='^$' -fuzz='^FuzzArena$' -fuzztime={{time}} -fuzzminimizetime=5x
    go test ./vector -run='^$' -fuzz='^FuzzMatchesSlice$' -fuzztime={{time}}
    go test ./vector -run='^$' -fuzz='^FuzzInlineMatchesSlice$' -fuzztime={{time}}
    go test ./hashmap -run='^$' -fuzz='^FuzzMatchesMap$' -fuzztime={{time}}
    go test ./hashmap -run='^$' -fuzz='^FuzzStringsMatchesMap$' -fuzztime={{time}}
    go test ./hashmap -run='^$' -fuzz='^FuzzInlineMatchesMap$' -fuzztime={{time}}
    go test ./hashmap -run='^$' -fuzz='^FuzzInlineStringsMatchesMap$' -fuzztime={{time}}
    go test ./btree -run='^$' -fuzz='^FuzzMatchesModel$' -fuzztime={{time}}
    go test ./btree -run='^$' -fuzz='^FuzzInlineMatchesModel$' -fuzztime={{time}}
    go test ./intern -run='^$' -fuzz='^FuzzMatchesModel$' -fuzztime={{time}}
    go test ./linkedlist -run='^$' -fuzz='^FuzzMatchesSlice$' -fuzztime={{time}}
    go test ./minheap -run='^$' -fuzz='^FuzzMatchesSortedSlice$' -fuzztime={{time}}
    go test ./pool -run='^$' -fuzz='^FuzzMatchesModel$' -fuzztime={{time}}
    go test ./heapslab -run='^$' -fuzz='^FuzzPoolMatchesModel$' -fuzztime={{time}}
    go test ./heapslab -run='^$' -fuzz='^FuzzArenaMatchesModel$' -fuzztime={{time}}
    go test ./heapref -run='^$' -fuzz='^FuzzMatchesModel$' -fuzztime={{time}}
    go test ./union -run='^$' -fuzz='^FuzzMatchesModel$' -fuzztime={{time}}

# Run every benchmark, including the GC comparison.
bench:
    go test -run='^$' -bench=. ./...

# Format every Go source in place with gofmt.
fmt:
    gofmt -w .

# Recompute the vendorHash in nix/package.nix from go.mod and go.sum.
vendor-hash:
    nix run github:stubbedev/lys-ci/da3b6d13484c3cb7245cd58544216beb4d72ea08#vendor-hash -- nix/package.nix .#default.goModules
