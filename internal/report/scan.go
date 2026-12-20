package report

import (
	"errors"
	"fmt"
	"io"
)

const (
	chunkSize       = 1 << 16
	foundGraphic    = "`%c`"
	foundByteFormat = "byte 0x%02x"
	foundEnd        = "the end of the input"
	expectString    = "a string"
	expectValue     = "a value"
	expectValueEnd  = "the end of the value"
	expectInputEnd  = foundEnd
	graphicFirst    = '!'
	graphicLast     = '~'
	byteSpace       = ' '
	byteTab         = '\t'
	byteNewline     = '\n'
	byteReturn      = '\r'
	byteQuote       = '"'
	byteBackslash   = '\\'
	byteOpenObject  = '{'
	byteCloseObject = '}'
	byteOpenArray   = '['
	byteCloseArray  = ']'
	byteComma       = ','
	byteColon       = ':'
)

type Found int16

const FoundEnd Found = -1

func foundByte(b byte) Found {
	return Found(b)
}

func (f Found) String() string {
	switch {
	case f == FoundEnd:
		return foundEnd
	case f >= graphicFirst && f <= graphicLast:
		return fmt.Sprintf(foundGraphic, rune(f))
	}
	return fmt.Sprintf(foundByteFormat, int(f))
}

func isWhitespace(b byte) bool {
	return b == byteSpace || b == byteTab || b == byteNewline || b == byteReturn
}

func structural(b byte) bool {
	switch b {
	case byteQuote, byteBackslash, byteOpenObject, byteCloseObject, byteOpenArray, byteCloseArray:
		return true
	}
	return false
}

func delimiter(b byte) bool {
	return isWhitespace(b) || b == byteComma || b == byteCloseObject || b == byteCloseArray
}

type step uint8

const (
	stepContinue step = iota
	stepInclude
	stepExclude
)

type captureMode struct {
	scalar   bool
	depth    uint32
	inString bool
	escaped  bool
}

func (m *captureMode) marked(b byte) bool {
	switch {
	case m.scalar:
		return delimiter(b)
	case m.escaped:
		return true
	}
	return structural(b)
}

func (m *captureMode) step(b byte) step {
	if m.scalar {
		if delimiter(b) {
			return stepExclude
		}
		return stepContinue
	}
	if m.inString {
		switch {
		case m.escaped:
			m.escaped = false
		case b == byteBackslash:
			m.escaped = true
		case b == byteQuote:
			m.inString = false
			if m.depth == 0 {
				return stepInclude
			}
		}
		return stepContinue
	}
	switch b {
	case byteQuote:
		m.inString = true
	case byteOpenObject, byteOpenArray:
		m.depth++
	case byteCloseObject, byteCloseArray:
		if m.depth > 0 {
			m.depth--
		}
		if m.depth == 0 {
			return stepInclude
		}
	}
	return stepContinue
}

type scanner struct {
	reader   io.Reader
	buffer   []byte
	start    int
	end      int
	consumed uint64
	pending  error
}

func newScanner(reader io.Reader) *scanner {
	return &scanner{reader: reader, buffer: make([]byte, chunkSize)}
}

func (s *scanner) offset() uint64 {
	return s.consumed + uint64(s.start)
}

func (s *scanner) fill() (bool, error) {
	if s.start < s.end {
		return true, nil
	}
	s.consumed += uint64(s.end)
	s.start, s.end = 0, 0
	for {
		if s.pending != nil {
			if errors.Is(s.pending, io.EOF) {
				return false, nil
			}
			return false, &IOError{Err: s.pending}
		}
		read, err := s.reader.Read(s.buffer)
		s.pending = err
		if read > 0 {
			s.end = read
			return true, nil
		}
	}
}

func (s *scanner) available() []byte {
	return s.buffer[s.start:s.end]
}

func (s *scanner) advance(count int) {
	s.start = min(s.start+count, s.end)
}

func (s *scanner) peek() (Found, error) {
	for {
		filled, err := s.fill()
		if err != nil || !filled {
			return FoundEnd, err
		}
		for at, b := range s.available() {
			if !isWhitespace(b) {
				s.advance(at)
				return foundByte(b), nil
			}
		}
		s.advance(s.end)
	}
}

func (s *scanner) unexpected(expected string, found Found) error {
	return &SyntaxError{Offset: s.offset(), Expected: expected, Found: found}
}

func (s *scanner) expect(b byte, expected string) error {
	found, err := s.peek()
	if err != nil {
		return err
	}
	if found != foundByte(b) {
		return s.unexpected(expected, found)
	}
	s.advance(1)
	return nil
}

func (s *scanner) string(out []byte) ([]byte, error) {
	found, err := s.peek()
	if err != nil {
		return out, err
	}
	if found != foundByte(byteQuote) {
		return out, s.unexpected(expectString, found)
	}
	return s.capture(out, captureMode{})
}

func (s *scanner) value(out []byte) ([]byte, error) {
	found, err := s.peek()
	if err != nil {
		return out, err
	}
	switch found {
	case foundByte(byteOpenObject), foundByte(byteOpenArray), foundByte(byteQuote):
		return s.capture(out, captureMode{})
	case foundByte(byteCloseObject), foundByte(byteCloseArray), foundByte(byteComma), foundByte(byteColon), FoundEnd:
		return out, s.unexpected(expectValue, found)
	}
	return s.capture(out, captureMode{scalar: true})
}

func (s *scanner) capture(out []byte, mode captureMode) ([]byte, error) {
	out = out[:0]
	for {
		filled, err := s.fill()
		if err != nil {
			return out, err
		}
		if !filled {
			if mode.scalar && len(out) > 0 {
				return out, nil
			}
			return out, s.unexpected(expectValueEnd, FoundEnd)
		}
		chunk := s.available()
		taken, finished := len(chunk), false
		for at, b := range chunk {
			if !mode.marked(b) {
				continue
			}
			switch mode.step(b) {
			case stepInclude:
				taken, finished = at+1, true
			case stepExclude:
				taken, finished = at, true
			case stepContinue:
			}
			if finished {
				break
			}
		}
		out = append(out, chunk[:taken]...)
		s.advance(taken)
		if finished {
			return out, nil
		}
	}
}

func (s *scanner) finish() error {
	found, err := s.peek()
	if err != nil {
		return err
	}
	if found != FoundEnd {
		return s.unexpected(expectInputEnd, found)
	}
	return nil
}
