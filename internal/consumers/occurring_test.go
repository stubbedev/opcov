package consumers

import (
	"testing"

	"github.com/stubbedev/opcov/internal/frozen/frozentest"
)

func TestEveryValueThatCanBeStoredIsListed(t *testing.T) {
	for _, name := range []string{"Reference", "EntryPoint", "sender", "naming"} {
		frozentest.EveryImplementation(t, ".", name, occurring)
	}
}
