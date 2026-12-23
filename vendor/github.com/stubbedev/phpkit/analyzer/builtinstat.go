package analyzer

import "github.com/stubbedev/phpkit/types"

const (
	functionStat       = "stat"
	functionLstat      = "lstat"
	functionFstat      = "fstat"
	classSplFileObject = "SplFileObject"
)

const (
	statDev     = "dev"
	statIno     = "ino"
	statMode    = "mode"
	statNlink   = "nlink"
	statUID     = "uid"
	statGID     = "gid"
	statRdev    = "rdev"
	statSize    = "size"
	statAtime   = "atime"
	statMtime   = "mtime"
	statCtime   = "ctime"
	statBlksize = "blksize"
	statBlocks  = "blocks"
)

var statFields = [...]string{statDev, statIno, statMode, statNlink, statUID, statGID, statRdev, statSize, statAtime, statMtime, statCtime, statBlksize, statBlocks}

type statReturning struct{}

func (statReturning) Callees() []Callee {
	return []Callee{{Name: functionStat}, {Name: functionLstat}, {Name: functionFstat}, {Class: classSplFileObject, Name: functionFstat}}
}

func (statReturning) ReturnType(c Call) (types.Type, bool) {
	ar := c.Arena
	items := make([]types.Type, 0, 2*len(statFields))
	for i := range statFields {
		items = append(items, ar.ShapeItem(ar.IntLit(int64(i)), ar.Int(), false))
	}
	for _, field := range statFields {
		items = append(items, ar.ShapeItem(ar.StringLit(field), ar.Int(), false))
	}
	stat := ar.Shape(types.ShapeSpec{Items: items})
	if c.Kind != FunctionCall {
		return stat, true
	}
	return ar.Union(stat, ar.False()), true
}
