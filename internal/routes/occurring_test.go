package routes

import (
	"testing"

	"github.com/stubbedev/opcov/internal/frozen/frozentest"
)

func TestEveryValueThatCanBeStoredIsListed(t *testing.T) {
	for _, name := range []string{"registration"} {
		frozentest.EveryImplementation(t, ".", name, Registrations())
	}
}
