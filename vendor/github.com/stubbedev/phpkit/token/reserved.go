package token

const longestTypeWord = len(TextIterable)

var (
	builtinTypes = map[string]Version{
		TextArray: PHP74, TextCallable: PHP74, TextBool: PHP74, TextInt: PHP74, TextFloat: PHP74, TextString: PHP74,
		TextIterable: PHP74, TextVoid: PHP74, TextObject: PHP74, TextNull: PHP80, TextFalse: PHP80, TextMixed: PHP80,
		TextNever: PHP81, TextTrue: PHP82,
	}
	reservedClassNames = map[string]Version{
		TextBool: PHP74, TextFalse: PHP74, TextFloat: PHP74, TextInt: PHP74, TextNull: PHP74, TextParent: PHP74,
		TextSelf: PHP74, TextStatic: PHP74, TextString: PHP74, TextTrue: PHP74, TextVoid: PHP74, TextIterable: PHP74,
		TextObject: PHP74, TextMixed: PHP80, TextNever: PHP81, TextArray: PHP85, TextCallable: PHP85,
	}
)

// IsBuiltinType tells whether a name in a type is no class. Self, parent and static are not
// among them.
func IsBuiltinType(name string, v Version) bool { return inSince(builtinTypes, name, v) }

// IsReservedClassName tells whether no class may have the name in that version.
func IsReservedClassName(name string, v Version) bool { return inSince(reservedClassNames, name, v) }

// IsSpecialConstant reports whether name is a constant no code can declare.
func IsSpecialConstant(name string) bool {
	return EqualFoldASCII(name, TextNull) || EqualFoldASCII(name, TextTrue) || EqualFoldASCII(name, TextFalse)
}

// IsClassFetchWord tells whether a name is self, parent or static.
func IsClassFetchWord(name string) bool {
	return EqualFoldASCII(name, TextSelf) || EqualFoldASCII(name, TextParent) || EqualFoldASCII(name, TextStatic)
}

func inSince(words map[string]Version, name string, v Version) bool {
	if len(name) > longestTypeWord {
		return false
	}
	var buf [longestTypeWord]byte
	since, ok := words[string(AppendLowerASCII(buf[:0], name))]
	return ok && since <= v
}
