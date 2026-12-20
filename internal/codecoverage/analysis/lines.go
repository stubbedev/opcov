package analysis

import "strings"

func linesOfCode(src source, attached comments) LinesOfCode {
	lines := max(strings.Count(src.text, newline), strings.Count(src.text, carriageReturn)) + 1
	commentLines := lineSet{}
	for _, t := range attached.attached {
		commentLines.addRange(src.tokenLine(t), src.tokenEndLine(t))
	}
	return LinesOfCode{Lines: lines, Comments: len(commentLines), NonComment: lines - len(commentLines)}
}
