package codecoverage

import (
	"strconv"
	"strings"
)

const (
	serialArray      = "a:"
	serialObject     = "O:"
	serialString     = "s:"
	serialInteger    = "i:"
	serialBoolean    = "b:"
	serialFloat      = "d:"
	serialOpen       = ":{"
	serialClose      = "}"
	serialEnd        = ";"
	serialNull       = "N;"
	serialQuote      = "\""
	serialSeparator  = ":"
	privateMarker    = "\x00"
	serialFalse      = "0"
	serialTrue       = "1"
	negativeMarker   = '-'
	firstDigit       = '0'
	lastDigit        = '9'
	integerBits      = 64
	maxIntegerDigits = 20
)

type serialWriter struct {
	out strings.Builder
}

func (w *serialWriter) text(value string) {
	w.out.WriteString(serialString + strconv.Itoa(len(value)) + serialSeparator + serialQuote + value + serialQuote + serialEnd)
}

func (w *serialWriter) integer(value int) {
	w.out.WriteString(serialInteger + strconv.Itoa(value) + serialEnd)
}

func (w *serialWriter) boolean(value bool) {
	flag := serialFalse
	if value {
		flag = serialTrue
	}
	w.out.WriteString(serialBoolean + flag + serialEnd)
}

func (w *serialWriter) null() {
	w.out.WriteString(serialNull)
}

func (w *serialWriter) zeroFloat() {
	w.out.WriteString(serialFloat + zeroDigit + serialEnd)
}

func numericKey(key string) (int, bool) {
	if key == "" || len(key) > maxIntegerDigits {
		return 0, false
	}
	digits := key
	if digits[0] == negativeMarker {
		digits = digits[1:]
	}
	if digits == "" || (digits[0] == firstDigit && len(digits) > 1) || (key[0] == negativeMarker && digits == zeroDigit) {
		return 0, false
	}
	for index := range len(digits) {
		if digits[index] < firstDigit || digits[index] > lastDigit {
			return 0, false
		}
	}
	value, err := strconv.ParseInt(key, decimalBase, integerBits)
	return int(value), err == nil
}

func (w *serialWriter) key(key string) {
	if number, numeric := numericKey(key); numeric {
		w.integer(number)
		return
	}
	w.text(key)
}

func (w *serialWriter) array(size int, body func()) {
	w.out.WriteString(serialArray + strconv.Itoa(size) + serialOpen)
	body()
	w.out.WriteString(serialClose)
}

func (w *serialWriter) object(class string, size int, body func()) {
	w.out.WriteString(serialObject + strconv.Itoa(len(class)) + serialSeparator + serialQuote + class + serialQuote + serialSeparator + strconv.Itoa(size) + serialOpen)
	body()
	w.out.WriteString(serialClose)
}

func processedDataProperty(name string) string {
	return privateMarker + processedData + privateMarker + name
}
