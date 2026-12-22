package checkup

import "github.com/stubbedev/opcov/internal/strictjson"

const (
	structConflict = "Conflict"
	structStatus   = "Status"
	structProbe    = "ProbeRun"
	structChild    = "ChildReport"
)

type conflict struct {
	code    string
	problem string
	fix     string
}

type status struct {
	offReason *string
	offCode   *string
	vmKind    string
	conflicts []conflict
}

type probeRun struct {
	covered    []uint32
	executable []uint32
	outcomes   uint64
}

type childReport struct {
	loaded       bool
	php          string
	zts          bool
	sapi         string
	iniFile      *string
	scannedFiles *string
	version      *string
	refusal      *string
	probe        *probeRun
	status       *status
}

type member[T any] struct {
	name     string
	optional bool
	decode   func(d *strictjson.Decoder, into *T) error
}

func required[T, V any](name string, field func(*T) *V, decode func(*strictjson.Decoder) (V, error)) member[T] {
	return member[T]{name: name, decode: func(d *strictjson.Decoder, into *T) error {
		value, err := decode(d)
		*field(into) = value
		return err
	}}
}

func optional[T, V any](name string, field func(*T) **V, decode func(*strictjson.Decoder) (V, error)) member[T] {
	return member[T]{name: name, optional: true, decode: func(d *strictjson.Decoder, into *T) error {
		if null, err := d.Null(); err != nil || null {
			return err
		}
		value, err := decode(d)
		*field(into) = &value
		return err
	}}
}

func object[T any](name string, members []member[T]) func(*strictjson.Decoder) (T, error) {
	spec := strictjson.Struct{Name: name, Fields: make([]strictjson.Field, len(members))}
	for index, m := range members {
		spec.Fields[index] = strictjson.Field{Name: m.name, Optional: m.optional}
	}
	return func(d *strictjson.Decoder) (T, error) {
		var value T
		err := d.Struct(spec, func(index int) error { return members[index].decode(d, &value) })
		return value, err
	}
}

func list[T any](item func(*strictjson.Decoder) (T, error)) func(*strictjson.Decoder) ([]T, error) {
	return func(d *strictjson.Decoder) ([]T, error) { return strictjson.Slice(d, item) }
}

var (
	text   = (*strictjson.Decoder).String
	flag   = (*strictjson.Decoder).Bool
	number = (*strictjson.Decoder).Uint32

	decodeConflict = object(structConflict, []member[conflict]{
		required(fieldCode, func(c *conflict) *string { return &c.code }, text),
		required(fieldProblem, func(c *conflict) *string { return &c.problem }, text),
		required(fieldFix, func(c *conflict) *string { return &c.fix }, text),
	})
	decodeStatus = object(structStatus, []member[status]{
		optional("off_reason", func(s *status) **string { return &s.offReason }, text),
		optional("off_code", func(s *status) **string { return &s.offCode }, text),
		required(fieldVMKind, func(s *status) *string { return &s.vmKind }, text),
		required("conflicts", func(s *status) *[]conflict { return &s.conflicts }, list(decodeConflict)),
	})
	decodeProbe = object(structProbe, []member[probeRun]{
		required("covered", func(p *probeRun) *[]uint32 { return &p.covered }, list(number)),
		required("executable", func(p *probeRun) *[]uint32 { return &p.executable }, list(number)),
		required("outcomes", func(p *probeRun) *uint64 { return &p.outcomes }, (*strictjson.Decoder).Usize),
	})
	decodeChild = object(structChild, []member[childReport]{
		required("loaded", func(c *childReport) *bool { return &c.loaded }, flag),
		required(fieldPHP, func(c *childReport) *string { return &c.php }, text),
		required(fieldZTS, func(c *childReport) *bool { return &c.zts }, flag),
		required(fieldSAPI, func(c *childReport) *string { return &c.sapi }, text),
		optional(fieldIniFile, func(c *childReport) **string { return &c.iniFile }, text),
		optional(fieldScannedFiles, func(c *childReport) **string { return &c.scannedFiles }, text),
		optional("version", func(c *childReport) **string { return &c.version }, text),
		optional("refusal", func(c *childReport) **string { return &c.refusal }, text),
		optional("probe", func(c *childReport) **probeRun { return &c.probe }, decodeProbe),
		optional("status", func(c *childReport) **status { return &c.status }, decodeStatus),
	})
)

func parseChild(content []byte) (childReport, error) {
	var child childReport
	err := strictjson.Decode(content, func(d *strictjson.Decoder) error {
		var err error
		child, err = decodeChild(d)
		return err
	})
	return child, err
}
