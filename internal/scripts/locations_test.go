package scripts

import (
	"testing"

	"github.com/stubbedev/opcov/internal/frozen/frozentest"
)

func TestEveryLocationIsListed(t *testing.T) {
	frozentest.EveryImplementation(t, ".", "Location", Locations())
}
