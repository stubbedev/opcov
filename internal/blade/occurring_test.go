package blade

import (
	"testing"

	"github.com/stubbedev/opcov/internal/frozen/frozentest"
)

func TestEveryValueThatCanBeStoredIsListed(t *testing.T) {
	for _, name := range []string{"custom", "Piece", "LivewireArguments"} {
		frozentest.EveryImplementation(t, ".", name, occurring)
	}
}
