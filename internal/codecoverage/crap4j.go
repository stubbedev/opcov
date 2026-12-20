package codecoverage

import (
	"strconv"
)

const (
	DefaultCrap4JThreshold = 30
	crapGlobalPackage      = "global"
	crapTimestamp          = "1970-01-01 00:00:00"
	crapStatsName          = "Method Crap Stats"
	crapResult             = "crap_result"
	crapProject            = "project"
	crapTimestampTag       = "timestamp"
	crapStatsTag           = "stats"
	crapMethods            = "methods"
	crapMethod             = "method"
	crapName               = "name"
	crapMethodCount        = "methodCount"
	crapCrapMethodCount    = "crapMethodCount"
	crapCrapLoad           = "crapLoad"
	crapTotalCrap          = "totalCrap"
	crapMethodPercent      = "crapMethodPercent"
	crapPackage            = "package"
	crapClassName          = "className"
	crapMethodName         = "methodName"
	crapMethodSignature    = "methodSignature"
	crapFullMethod         = "fullMethod"
	crapCrap               = "crap"
	crapComplexity         = "complexity"
	crapCoverage           = "coverage"
	roundPlaces            = 2
	floatBits              = 64
)

type crapStats struct {
	threshold int
	count     int
	crappy    int
	load      float64
	total     float64
}

func parseCrap(crap string) float64 {
	value, _ := strconv.ParseFloat(crap, floatBits)
	return value
}

func (c *crapStats) crapLoad(crap float64, complexity int, coverage float64) float64 {
	if crap < float64(c.threshold) {
		return 0
	}
	return float64(complexity)*(1-coverage/percent) + float64(complexity)/float64(c.threshold)
}

func (c *crapStats) methods(file *File, list *element) {
	namespace := crapGlobalPackage
	for _, unit := range file.ClassesAndTraits() {
		for _, method := range unit.Methods {
			crap := parseCrap(method.Crap)
			load := c.crapLoad(crap, method.Measured.Complexity, method.Coverage)
			c.total += crap
			c.load += load
			c.count++
			if crap >= float64(c.threshold) {
				c.crappy++
			}
			if unit.Namespace != "" {
				namespace = unit.Namespace
			}
			list.add(newElement(crapMethod).add(
				textElement(crapPackage, ensureUTF8(namespace)),
				textElement(crapClassName, ensureUTF8(unit.Name)),
				textElement(crapMethodName, ensureUTF8(method.Name)),
				textElement(crapMethodSignature, ensureUTF8(method.Signature)),
				textElement(crapFullMethod, ensureUTF8(method.Signature)),
				textElement(crapCrap, phpFloatString(phpRound(crap, roundPlaces, halfAwayFromZero))),
				textElement(crapComplexity, strconv.Itoa(method.Measured.Complexity)),
				textElement(crapCoverage, phpFloatString(phpRound(method.Coverage, roundPlaces, halfAwayFromZero))),
				textElement(crapCrapLoad, phpFloatString(phpRound(load, 0, halfAwayFromZero))),
			))
		}
	}
}

func Crap4J(m *Model, threshold int) string {
	stats := &crapStats{threshold: threshold}
	list := newElement(crapMethods)
	for _, entry := range m.Tree.Ordered {
		stats.methods(m.Files[entry.Index], list)
	}
	percentCrappy := zeroDigit
	if stats.count > 0 {
		percentCrappy = phpFloatString(phpRound(float64(percent*stats.crappy)/float64(stats.count), roundPlaces, halfAwayFromZero))
	}
	root := newElement(crapResult).add(
		newElement(crapProject),
		textElement(crapTimestampTag, crapTimestamp),
		newElement(crapStatsTag).add(
			textElement(crapName, crapStatsName),
			textElement(crapMethodCount, strconv.Itoa(stats.count)),
			textElement(crapCrapMethodCount, strconv.Itoa(stats.crappy)),
			textElement(crapCrapLoad, phpFloatString(phpRound(stats.load, 0, halfAwayFromZero))),
			textElement(crapTotalCrap, phpFloatString(stats.total)),
			textElement(crapMethodPercent, percentCrappy),
		),
		list,
	)
	return domDeclaration + root.fragment(0)
}
