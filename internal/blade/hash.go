package blade

import (
	"encoding/binary"
	"fmt"
	"math/bits"
)

const (
	prime32First  uint64 = 0x9E3779B1
	prime32Second uint64 = 0x85EBCA77
	prime32Third  uint64 = 0xC2B2AE3D
	prime64First  uint64 = 0x9E3779B185EBCA87
	prime64Second uint64 = 0xC2B2AE3D27D4EB4F
	prime64Third  uint64 = 0x165667B19E3779F9
	prime64Fourth uint64 = 0x85EBCA77C2B2AE63
	prime64Fifth  uint64 = 0x27D4EB2F165667C5
	primeMixFirst uint64 = 0x165667919E3779F9
	primeMixLast  uint64 = 0x9FB21C651E98DF25

	stripeLength        = 64
	consumeRate         = 8
	midsizeStart        = 3
	midsizeLast         = 17
	secretMinimum       = 136
	lastAccumulatorSkip = 7
	mergeStart          = 11
	laneCount           = 8
	laneWidth           = 8
	mixWidth            = 16
	roundWidth          = 32
	initialRounds       = 4
	tinyLimit           = 3
	smallLimit          = 8
	mediumLimit         = 16
	largeLimit          = 128
	largerLimit         = 240
)

var xxhSecret = [192]byte{
	0xb8, 0xfe, 0x6c, 0x39, 0x23, 0xa4, 0x4b, 0xbe, 0x7c, 0x01, 0x81, 0x2c, 0xf7, 0x21, 0xad, 0x1c,
	0xde, 0xd4, 0x6d, 0xe9, 0x83, 0x90, 0x97, 0xdb, 0x72, 0x40, 0xa4, 0xa4, 0xb7, 0xb3, 0x67, 0x1f,
	0xcb, 0x79, 0xe6, 0x4e, 0xcc, 0xc0, 0xe5, 0x78, 0x82, 0x5a, 0xd0, 0x7d, 0xcc, 0xff, 0x72, 0x21,
	0xb8, 0x08, 0x46, 0x74, 0xf7, 0x43, 0x24, 0x8e, 0xe0, 0x35, 0x90, 0xe6, 0x81, 0x3a, 0x26, 0x4c,
	0x3c, 0x28, 0x52, 0xbb, 0x91, 0xc3, 0x00, 0xcb, 0x88, 0xd0, 0x65, 0x8b, 0x1b, 0x53, 0x2e, 0xa3,
	0x71, 0x64, 0x48, 0x97, 0xa2, 0x0d, 0xf9, 0x4e, 0x38, 0x19, 0xef, 0x46, 0xa9, 0xde, 0xac, 0xd8,
	0xa8, 0xfa, 0x76, 0x3f, 0xe3, 0x9c, 0x34, 0x3f, 0xf9, 0xdc, 0xbb, 0xc7, 0xc7, 0x0b, 0x4f, 0x1d,
	0x8a, 0x51, 0xe0, 0x4b, 0xcd, 0xb4, 0x59, 0x31, 0xc8, 0x9f, 0x7e, 0xc9, 0xd9, 0x78, 0x73, 0x64,
	0xea, 0xc5, 0xac, 0x83, 0x34, 0xd3, 0xeb, 0xc3, 0xc5, 0x81, 0xa0, 0xff, 0xfa, 0x13, 0x63, 0xeb,
	0x17, 0x0d, 0xdd, 0x51, 0xb7, 0xf0, 0xda, 0x49, 0xd3, 0x16, 0x55, 0x26, 0x29, 0xd4, 0x68, 0x9e,
	0x2b, 0x16, 0xbe, 0x58, 0x7d, 0x47, 0xa1, 0xfc, 0x8f, 0xf8, 0xb8, 0xd1, 0x7a, 0xd0, 0x31, 0xce,
	0x45, 0xcb, 0x3a, 0x8f, 0x95, 0x16, 0x04, 0x28, 0xaf, 0xd7, 0xfb, 0xca, 0xbb, 0x4b, 0x40, 0x7e,
}

type pair struct{ low, high uint64 }

func read64(input []byte, at int) uint64 { return binary.LittleEndian.Uint64(input[at:]) }

func read32(input []byte, at int) uint64 { return uint64(binary.LittleEndian.Uint32(input[at:])) }

func secret64(at int) uint64 { return read64(xxhSecret[:], at) }

func secret32(at int) uint64 { return read32(xxhSecret[:], at) }

func wide(left, right uint64) pair {
	high, low := bits.Mul64(left, right)
	return pair{low: low, high: high}
}

func fold(left, right uint64) uint64 {
	product := wide(left, right)
	return product.low ^ product.high
}

func avalanche64(hash uint64) uint64 {
	hash ^= hash >> 33
	hash *= prime64Second
	hash ^= hash >> 29
	hash *= prime64Third
	hash ^= hash >> 32
	return hash
}

func avalanche3(hash uint64) uint64 {
	hash ^= hash >> 37
	hash *= primeMixFirst
	hash ^= hash >> 32
	return hash
}

func hashEmpty() pair {
	return pair{
		low:  avalanche64(secret64(64) ^ secret64(72)),
		high: avalanche64(secret64(80) ^ secret64(88)),
	}
}

func hashTiny(input []byte) pair {
	length := len(input)
	first := uint64(input[0])
	middle := uint64(input[length>>1])
	last := uint64(input[length-1])
	combinedLow := first<<16 | middle<<24 | last | uint64(length)<<8
	combinedHigh := uint64(bits.RotateLeft32(bits.ReverseBytes32(uint32(combinedLow)), 13))
	flipLow := uint64(uint32(secret32(0) ^ secret32(4)))
	flipHigh := uint64(uint32(secret32(8) ^ secret32(12)))
	return pair{low: avalanche64(combinedLow ^ flipLow), high: avalanche64(combinedHigh ^ flipHigh)}
}

func hashSmall(input []byte) pair {
	length := len(input)
	joined := read32(input, 0) + read32(input, length-4)<<32
	keyed := joined ^ (secret64(16) ^ secret64(24))
	product := wide(keyed, prime64First+uint64(length)<<2)
	low, high := product.low, product.high
	high += low << 1
	low ^= high >> 3
	low ^= low >> 35
	low *= primeMixLast
	low ^= low >> 28
	return pair{low: low, high: avalanche3(high)}
}

func hashMedium(input []byte) pair {
	length := len(input)
	flipLow := secret64(32) ^ secret64(40)
	flipHigh := secret64(48) ^ secret64(56)
	inputLow := read64(input, 0)
	inputHigh := read64(input, length-8)
	product := wide(inputLow^inputHigh^flipLow, prime64First)
	low, high := product.low, product.high
	low += uint64(length-1) << 54
	inputHigh ^= flipHigh
	high += inputHigh + uint64(uint32(inputHigh))*(prime32Second-1)
	low ^= bits.ReverseBytes64(high)
	final := wide(low, prime64Second)
	return pair{low: avalanche3(final.low), high: avalanche3(final.high + high*prime64Second)}
}

func mix16(input []byte, at, secret int) uint64 {
	return fold(read64(input, at)^secret64(secret), read64(input, at+laneWidth)^secret64(secret+laneWidth))
}

func mix32(accumulator pair, input []byte, first, second, secret int) pair {
	accumulator.low += mix16(input, first, secret)
	accumulator.low ^= read64(input, second) + read64(input, second+laneWidth)
	accumulator.high += mix16(input, second, secret+mixWidth)
	accumulator.high ^= read64(input, first) + read64(input, first+laneWidth)
	return accumulator
}

func finishMix(accumulator pair, length uint64) pair {
	summed := accumulator.low + accumulator.high
	mixed := accumulator.low*prime64First + accumulator.high*prime64Fourth + length*prime64Second
	return pair{low: avalanche3(summed), high: -avalanche3(mixed)}
}

func hashLarge(input []byte) pair {
	length := len(input)
	accumulator := pair{low: uint64(length) * prime64First}
	if length > 32 {
		if length > 64 {
			if length > 96 {
				accumulator = mix32(accumulator, input, 48, length-64, 96)
			}
			accumulator = mix32(accumulator, input, 32, length-48, 64)
		}
		accumulator = mix32(accumulator, input, 16, length-32, 32)
	}
	accumulator = mix32(accumulator, input, 0, length-16, 0)
	return finishMix(accumulator, uint64(length))
}

func hashLarger(input []byte) pair {
	length := len(input)
	rounds := length / roundWidth
	accumulator := pair{low: uint64(length) * prime64First}
	for round := range initialRounds {
		at := round * roundWidth
		accumulator = mix32(accumulator, input, at, at+mixWidth, at)
	}
	accumulator = pair{low: avalanche3(accumulator.low), high: avalanche3(accumulator.high)}
	for round := initialRounds; round < rounds; round++ {
		at := round * roundWidth
		accumulator = mix32(accumulator, input, at, at+mixWidth, midsizeStart+(round-initialRounds)*roundWidth)
	}
	accumulator = mix32(accumulator, input, length-mixWidth, length-roundWidth, secretMinimum-midsizeLast-mixWidth)
	return finishMix(accumulator, uint64(length))
}

type accumulators [laneCount]uint64

func (a *accumulators) stripe(input []byte, at, secret int) {
	for lane := range laneCount {
		offset := lane * laneWidth
		data := read64(input, at+offset)
		key := data ^ secret64(secret+offset)
		a[lane^1] += data
		a[lane] += uint64(uint32(key)) * (key >> 32)
	}
}

func (a *accumulators) stripes(input []byte, at, count int) {
	for index := range count {
		a.stripe(input, at+index*stripeLength, index*consumeRate)
	}
}

func (a *accumulators) scramble() {
	secret := len(xxhSecret) - stripeLength
	for lane := range laneCount {
		value := a[lane]
		value ^= value >> 47
		value ^= secret64(secret + lane*laneWidth)
		a[lane] = value * prime32First
	}
}

func (a *accumulators) merge(secret int, start uint64) uint64 {
	result := start
	for pairIndex := range laneCount / 2 {
		lane := pairIndex * 2
		offset := secret + pairIndex*mixWidth
		result += fold(a[lane]^secret64(offset), a[lane+1]^secret64(offset+laneWidth))
	}
	return avalanche3(result)
}

func hashLong(input []byte) pair {
	length := len(input)
	lanes := accumulators{
		prime32Third, prime64First, prime64Second, prime64Third,
		prime64Fourth, prime32Second, prime64Fifth, prime32First,
	}
	perBlock := (len(xxhSecret) - stripeLength) / consumeRate
	block := stripeLength * perBlock
	blocks := (length - 1) / block
	for index := range blocks {
		lanes.stripes(input, index*block, perBlock)
		lanes.scramble()
	}
	consumed := block * blocks
	lanes.stripes(input, consumed, (length-1-consumed)/stripeLength)
	lanes.stripe(input, length-stripeLength, len(xxhSecret)-stripeLength-lastAccumulatorSkip)
	return pair{
		low:  lanes.merge(mergeStart, uint64(length)*prime64First),
		high: lanes.merge(len(xxhSecret)-stripeLength-mergeStart, ^(uint64(length) * prime64Second)),
	}
}

func xxh128(input []byte) string {
	var hash pair
	switch length := len(input); {
	case length == 0:
		hash = hashEmpty()
	case length <= tinyLimit:
		hash = hashTiny(input)
	case length <= smallLimit:
		hash = hashSmall(input)
	case length <= mediumLimit:
		hash = hashMedium(input)
	case length <= largeLimit:
		hash = hashLarge(input)
	case length <= largerLimit:
		hash = hashLarger(input)
	default:
		hash = hashLong(input)
	}
	return fmt.Sprintf("%016x%016x", hash.high, hash.low)
}
