package blade

import (
	"math/rand/v2"
	"slices"
	"testing"
)

type perByte struct {
	bytes   []byte
	origins []uint32
}

func (p perByte) slice(start, end int) perByte {
	return perByte{bytes: p.bytes[start:end], origins: p.origins[start:end]}
}

func (p perByte) with(other perByte) perByte {
	return perByte{bytes: slices.Concat(p.bytes, other.bytes), origins: slices.Concat(p.origins, other.origins)}
}

func generated(value string, origin uint32) perByte {
	return perByte{bytes: []byte(value), origins: slices.Repeat([]uint32{origin}, len(value))}
}

func assertOrigins(t *testing.T, got text, want perByte) {
	t.Helper()
	assertEqual(t, string(got.bytes), string(want.bytes), "the bytes differ")
	compiled := Compiled{php: string(got.bytes), spans: spans(got), lines: []uint32{0}}
	for at, origin := range want.origins {
		assertEqual(t, got.origin(at), origin, "the origin differs")
		located, ok := compiled.Locate(at)
		assertEqual(t, ok, true, "the byte has no location")
		assertEqual(t, located.Offset, origin, "the source map differs")
	}
}

func TestEveryByteKeepsItsOriginThroughCutsAndJoins(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	template := []byte("<x-a :b=\"$c\"/> {{ $d }} @if($e) f @endif")
	for range 2000 {
		source, _ := sourceText(template)
		known := perByte{bytes: template}
		for offset := range template {
			known.origins = append(known.origins, uint32(offset))
		}
		for range 8 {
			start := random.IntN(source.len() + 1)
			end := start + random.IntN(source.len()-start+1)
			cut, knownCut := source.slice(start, end), known.slice(start, end)
			origin := uint32(random.IntN(len(template)))
			inserted := "generated"[:random.IntN(4)]
			switch random.IntN(3) {
			case 0:
				source, known = concat(source.to(start), literal(inserted, origin), cut), known.slice(0, start).with(generated(inserted, origin)).with(knownCut)
			case 1:
				grown := cut.clip()
				grown.pushStr(inserted, origin)
				grown.push(source.from(end))
				source, known = grown, knownCut.with(generated(inserted, origin)).with(known.slice(end, len(known.bytes)))
			case 2:
				if !cut.isEmpty() {
					source, known = cut, knownCut
				}
			}
			assertOrigins(t, source, known)
		}
	}
}

func TestARepeatThatCannotBacktrackMatchesLikeOneThatTries(t *testing.T) {
	spaces := repeat(spaceClass(), 0, 2, greedy)
	for _, tail := range []node{lit(">"), seq(opt(lit("/")), lit(">")), seq(notBehind(setOf(" ")), lit(">")), oneOf(" >"), star(lit(">"))} {
		direct := newPattern(seq(lit("<"), spaces, tail))
		trying := newPattern(seqNode{lit("<"), spaces, tail})
		for _, haystack := range []string{"<>", "< >", "<  >", "<   >", "< />", "<", "< ", "<  ", "a<b< >"} {
			got, gotOK, err := direct.find([]byte(haystack))
			must(t, err)
			want, wantOK, err := trying.find([]byte(haystack))
			must(t, err)
			assertEqual(t, gotOK, wantOK, haystack)
			assertEqual(t, slices.Equal(got, want), true, haystack)
		}
	}
}
