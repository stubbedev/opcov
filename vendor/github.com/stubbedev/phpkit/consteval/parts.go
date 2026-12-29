package consteval

import "github.com/stubbedev/phpkit/token"

type PartKind uint8

const (
	PartText PartKind = iota
	PartDir
	PartFile
	PartConstant
	PartConstantOrGlobal
	numPartKinds
)

const (
	textPartName             = "text"
	dirPartName              = "dir"
	filePartName             = "file"
	constantPartName         = "constant"
	constantOrGlobalPartName = constantPartName + " or global"
)

var partKindNames = [numPartKinds]string{
	PartText: textPartName, PartDir: dirPartName, PartFile: filePartName, PartConstant: constantPartName, PartConstantOrGlobal: constantOrGlobalPartName,
}

func (k PartKind) String() string { return partKindNames[k] }

type Part struct {
	Kind PartKind
	Text string
}

// Parts gives the known texts and the unknown pieces that a text is joined from.
func (v Value) Parts() ([]Part, bool) { return v.AppendParts(nil) }

// AppendParts appends the Parts to dst.
func (v Value) AppendParts(dst []Part) ([]Part, bool) {
	switch v.kind {
	case Composite:
		return append(dst, *v.parts...), true
	case Path:
		return append(dst, Part{PartDir, v.text}), true
	case ThisFile:
		return append(dst, Part{Kind: PartFile}), true
	}
	s, ok := v.concatText()
	if !ok {
		return dst, false
	}
	return append(dst, Part{PartText, s}), true
}

func composite(left, right Value) (Value, bool) {
	joined, ok := left.AppendParts(nil)
	if !ok {
		return Value{}, false
	}
	if joined, ok = right.AppendParts(joined); !ok {
		return Value{}, false
	}
	parts, weight := joined[:0], 0
	for _, p := range joined {
		if weight += 1 + len(p.Text); weight > maxText {
			return Value{}, false
		}
		if last := len(parts) - 1; p.Kind == PartText && last >= 0 && parts[last].Kind == PartText {
			parts[last].Text += p.Text
			continue
		}
		if p.Kind != PartText || p.Text != token.TextNone {
			parts = append(parts, p)
		}
	}
	return Value{kind: Composite, parts: &parts}, true
}
