package views

import (
	"testing"

	"github.com/stubbedev/opcov/internal/frozen/frozentest"
)

func TestEveryKindOfHookIsListed(t *testing.T) {
	for _, name := range []string{"bladeCall", "livewireCall"} {
		frozentest.EveryImplementation(t, ".", name, Kinds())
	}
}
