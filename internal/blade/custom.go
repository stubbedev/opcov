package blade

import (
	"slices"
	"strings"
)

const (
	conditionClose = "): ?>"
	unlessPrefix   = "unless"
	elsePrefix     = "else"
	endPrefix      = "end"
)

type Piece interface{ piece() }

type TextPiece string

type ExpressionPiece struct{}

func (TextPiece) piece() {}

func (ExpressionPiece) piece() {}

type custom interface {
	compile(c *compiler, s *statement, value text, origin uint32) text
}

type Handler interface{ custom }

type TemplateHandler []Piece

type OpaqueHandler struct{}

func (h TemplateHandler) compile(_ *compiler, _ *statement, value text, origin uint32) text {
	var compiled text
	for _, part := range h {
		switch part := part.(type) {
		case TextPiece:
			compiled.pushStr(string(part), origin)
		case ExpressionPiece:
			compiled.push(value)
		}
	}
	return compiled
}

func (OpaqueHandler) compile(c *compiler, s *statement, _ text, origin uint32) text {
	c.recordDirective(s, RecognitionOpaque, origin)
	return text{}
}

type condition struct {
	name, opening, closing string
}

func (k condition) compile(_ *compiler, _ *statement, value text, origin uint32) text {
	compiled := buildAt(origin).lit(k.opening).lit(`\Illuminate\Support\Facades\Blade::check('` + k.name + "'")
	if !value.isEmpty() {
		compiled.lit(", ").add(value)
	}
	return compiled.lit(")").lit(k.closing).done()
}

type endCondition struct{}

func (endCondition) compile(_ *compiler, _ *statement, _ text, origin uint32) text {
	return literal(endIf, origin)
}

type componentAlias struct{ path string }

func (k componentAlias) compile(c *compiler, _ *statement, value text, origin uint32) text {
	c.recordInclusion(InclusionComponentAlias, []string{k.path}, value, origin)
	if !value.truthy() {
		return literal("<?php $__env->startComponent('"+k.path+"'); ?>", origin)
	}
	return buildAt(origin).lit("<?php $__env->startComponent('" + k.path + "', ").add(value).lit("); ?>").done()
}

type endComponentAlias struct{}

func (endComponentAlias) compile(_ *compiler, _ *statement, _ text, origin uint32) text {
	return literal(renderComponent, origin)
}

type includeAlias struct{ path string }

func (k includeAlias) compile(c *compiler, _ *statement, value text, origin uint32) text {
	c.recordInclusion(InclusionIncludeAlias, []string{k.path}, value, origin)
	data := value.stripParentheses()
	if !data.truthy() {
		data = literal("[]", origin)
	}
	return buildAt(origin).lit("<?php echo $__env->make('" + k.path + "', ").add(data).lit(definedVars + ")->render(); ?>").done()
}

type Directives struct {
	custom     map[string]custom
	conditions []string
}

func validDirectiveName(name string) bool {
	word := func(part string) bool {
		return part != "" && strings.IndexFunc(part, func(character rune) bool {
			return character >= 0x80 || !isWordByte(byte(character))
		}) < 0
	}
	if head, tail, found := strings.Cut(name, HintSeparator); found {
		return word(head) && word(tail)
	}
	return word(name)
}

func (d *Directives) register(name string, handler custom) error {
	if !validDirectiveName(name) {
		return &InvalidDirectiveError{Name: name}
	}
	if d.custom == nil {
		d.custom = map[string]custom{}
	}
	d.custom[name] = handler
	return nil
}

func (d *Directives) Directive(name string, handler Handler) error { return d.register(name, handler) }

func (d *Directives) Condition(name string) error {
	if !slices.Contains(d.conditions, name) {
		d.conditions = append(d.conditions, name)
	}
	registrations := []struct {
		name    string
		handler custom
	}{
		{name, condition{name: name, opening: "<?php if (", closing: conditionClose}},
		{unlessPrefix + name, condition{name: name, opening: "<?php if (! ", closing: conditionClose}},
		{elsePrefix + name, condition{name: name, opening: "<?php elseif (", closing: conditionClose}},
		{endPrefix + name, endCondition{}},
	}
	for _, registration := range registrations {
		if err := d.register(registration.name, registration.handler); err != nil {
			return err
		}
	}
	return nil
}

func aliasOf(path, alias string) string {
	if alias != "" {
		return alias
	}
	return afterLast(path, ".")
}

func (d *Directives) AliasComponent(path, alias string) error {
	alias = aliasOf(path, alias)
	if err := d.register(alias, componentAlias{path: path}); err != nil {
		return err
	}
	return d.register(endPrefix+alias, endComponentAlias{})
}

func (d *Directives) AliasInclude(path, alias string) error {
	return d.register(aliasOf(path, alias), includeAlias{path: path})
}

func (d *Directives) get(name string) (custom, bool) {
	handler, ok := d.custom[name]
	return handler, ok
}
