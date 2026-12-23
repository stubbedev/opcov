package codex

func (m Member) NumParams() int { return int(m.r().params.count) }

func (m Member) Param(i int) Param { return Param{m.f, m.r().params.first + uint32(i)} }

func (m Member) NumAssertions() int { return int(m.signature().asserts.count) }

func (m Member) Assertion(i int) Assertion {
	return Assertion{m.f, m.signature().asserts.first + uint32(i)}
}

func (m Member) NumTemplates() int { return int(m.signature().templates.count) }

func (m Member) Template(i int) Template {
	return Template{m.f, m.signature().templates.first + uint32(i)}
}

func (c ClassLike) NumTemplates() int { return int(c.r().templates.count) }

func (c ClassLike) Template(i int) Template { return Template{c.f, c.r().templates.first + uint32(i)} }
