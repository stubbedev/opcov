package discovery

import "github.com/stubbedev/phpkit/token"

type outcome uint8

const (
	unsure outcome = iota
	runs
	skipped
)

func (o outcome) negated() outcome {
	switch o {
	case runs:
		return skipped
	case skipped:
		return runs
	}
	return unsure
}

func (o outcome) within(outer outcome) outcome {
	switch {
	case outer == skipped || o == skipped:
		return skipped
	case outer == unsure:
		return unsure
	}
	return o
}

// Schema runs the migrations and gives the tables that are left.
func (m Migrations) Schema(keys ModelKeys) Schema {
	s := Schema{tables: map[string]schemaTable{}}
	outcomes := make([]outcome, m.slots+1)
	outcomes[alwaysRuns] = runs
	for _, o := range m.ops {
		if o.kind == opCheck {
			outcomes[o.slot] = s.holds(o).within(outcomes[o.when])
			continue
		}
		switch outcomes[o.when] {
		case runs:
			s.apply(o, keys)
		case unsure:
			s.perhaps(o, keys)
		}
	}
	return s
}

func (s *Schema) holds(o op) outcome {
	if o.table == token.TextNone {
		return unsure
	}
	t, ok := s.tables[o.table]
	found := runs
	switch {
	case !ok && s.open:
		return unsure
	case !ok:
		found = skipped
	case o.name != token.TextNone:
		switch _, presence := s.Column(o.table, o.name); presence {
		case Unknown:
			return unsure
		case Missing:
			found = skipped
		}
	case t.unknown || t.createdIn != alwaysRuns:
		return unsure
	}
	if o.negated {
		return found.negated()
	}
	return found
}

func newTable(createdIn runSlot) schemaTable {
	return schemaTable{columns: map[string]schemaColumn{}, createdIn: createdIn}
}

func (s *Schema) forget() {
	for name := range s.tables {
		s.tables[name] = schemaTable{unknown: true}
	}
	s.open = true
}

func (s *Schema) apply(o op, keys ModelKeys) {
	switch o.kind {
	case opUnknownSchema:
		s.forget()
	case opUnnamedTable:
		s.open = true
	case opCreate:
		s.tables[o.table] = newTable(alwaysRuns)
	case opDropTable:
		delete(s.tables, o.table)
	case opDropAllTables:
		clear(s.tables)
		s.open = false
	case opRawTable:
		s.tables[o.table] = schemaTable{unknown: true}
	case opRenameTable:
		if t, ok := s.tables[o.table]; ok {
			delete(s.tables, o.table)
			s.tables[o.to] = t
		} else if s.open {
			s.tables[o.to] = schemaTable{unknown: true}
		}
	default:
		if t, ok := s.tables[o.table]; ok && !t.unknown {
			s.alterColumn(t, o, keys)
		}
	}
}

func (s *Schema) perhaps(o op, keys ModelKeys) {
	t, ok := s.tables[o.table]
	switch o.kind {
	case opUnknownSchema, opUnnamedTable, opRawTable:
		s.apply(o, keys)
	case opDropAllTables:
		s.forget()
	case opCreate:
		if ok || s.open {
			s.tables[o.table] = schemaTable{unknown: true}
			return
		}
		s.tables[o.table] = newTable(o.when)
	case opDropTable:
		if ok {
			s.tables[o.table] = schemaTable{unknown: true}
		}
	case opRenameTable:
		if ok || s.open {
			s.tables[o.table], s.tables[o.to] = schemaTable{unknown: true}, schemaTable{unknown: true}
		}
	default:
		switch {
		case !ok || t.unknown:
		case t.createdIn == o.when:
			s.alterColumn(t, o, keys)
		default:
			s.perhapsColumn(t, o, keys)
		}
	}
}

func (s *Schema) alterColumn(t schemaTable, o op, keys ModelKeys) {
	switch o.kind {
	case opSetColumn:
		t.columns[o.name] = schemaColumn{Column: o.column}
	case opDropColumn:
		delete(t.columns, o.name)
	case opRenameColumn:
		if c, ok := t.columns[o.name]; ok {
			delete(t.columns, o.name)
			t.columns[o.to] = c
		}
	case opUnknownTable:
		s.tables[o.table] = schemaTable{unknown: true}
	case opForeignKey:
		if name, column, ok := s.foreignKey(o, keys); ok {
			t.columns[name] = schemaColumn{Column: column}
		} else {
			s.tables[o.table] = schemaTable{unknown: true}
		}
	}
}

func (s *Schema) perhapsColumn(t schemaTable, o op, keys ModelKeys) {
	switch o.kind {
	case opSetColumn:
		t.columns[o.name] = schemaColumn{unknown: true}
	case opDropColumn, opRenameColumn:
		if _, ok := t.columns[o.name]; !ok {
			return
		}
		t.columns[o.name] = schemaColumn{unknown: true}
		if o.kind == opRenameColumn {
			t.columns[o.to] = schemaColumn{unknown: true}
		}
	case opUnknownTable:
		s.tables[o.table] = schemaTable{unknown: true}
	case opForeignKey:
		if name, _, ok := s.foreignKey(o, keys); ok {
			t.columns[name] = schemaColumn{unknown: true}
		} else {
			s.tables[o.table] = schemaTable{unknown: true}
		}
	}
}

func (s *Schema) foreignKey(o op, keys ModelKeys) (string, Column, bool) {
	key, presence := keys(o.model)
	if presence == Unknown {
		return token.TextNone, Column{}, false
	}
	name, named := o.name, true
	switch {
	case o.keyed:
	case presence == Present:
		name = key.ForeignKey
	default:
		name, named = ForeignKey(o.model, defaultKey)
	}
	column := o.column
	if named && o.byID {
		column.Type = ColumnInt
		ref, found := s.Column(key.Table, key.Key)
		if presence == Present && found == Present {
			column.Type = ref.Type
		}
		if o.unsigned && (presence != Present || found != Present || ref.Type == ColumnInt) {
			column.Type = ColumnNonNegativeInt
		}
	}
	return name, column, named
}
