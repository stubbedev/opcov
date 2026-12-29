package consteval

import (
	"fmt"
	"strconv"
	"strings"
)

const (
	shownText      = "%q"
	shownPath      = "path "
	shownPart      = "%s %q"
	shownParts     = "parts "
	shownFloat     = "float "
	shownSeparator = ", "
	shownArrow     = " => "
	shownOpen      = "["
	shownClose     = "]"
	shownRest      = " ..."
)

// String shows the value for a reader: a text in quotes, a path relative to the directory
// of the file as path ./x, an array with its keys and with ... where items may be missing.
func (v Value) String() string {
	switch v.kind {
	case String:
		return fmt.Sprintf(shownText, v.text)
	case Path:
		p, _ := v.Path()
		return shownPath + p
	case Int:
		return strconv.FormatInt(v.num, 10)
	case Bool:
		return strconv.FormatBool(v.num != 0)
	case Composite:
		shown := make([]string, len(*v.parts))
		for i, p := range *v.parts {
			shown[i] = fmt.Sprintf(shownPart, p.Kind, p.Text)
		}
		return shownParts + strings.Join(shown, shownSeparator)
	case Float:
		f, _ := v.Float()
		return shownFloat + strconv.FormatFloat(f, floatFormat, -1, floatBits)
	case Array:
		shown := make([]string, len(v.items))
		for i, item := range v.items {
			shown[i] = item.Key.String() + shownArrow + item.Value.String()
		}
		rest := strings.Join(shown, shownSeparator)
		if !v.Complete() {
			rest += shownRest
		}
		return shownOpen + rest + shownClose
	}
	return v.kind.String()
}
