package views

import (
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	prologueOpen  = "<?php /**"
	prologueTag   = "\n * @var "
	prologueClose = "\n */ ; ?>"
	environment   = "__env"
)

type Declared struct {
	Type     string
	Variable string
}

func Prologue(declared []Declared) string {
	if len(declared) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString(prologueOpen)
	for _, d := range declared {
		b.WriteString(prologueTag)
		b.WriteString(d.Type)
		b.WriteByte(' ')
		b.WriteString(token.TextVariablePrefix)
		b.WriteString(d.Variable)
	}
	b.WriteString(prologueClose)
	return b.String()
}

var factoryPrologue = Prologue([]Declared{{Type: token.TextNamespaceSeparator + ClassFactory, Variable: environment}})
