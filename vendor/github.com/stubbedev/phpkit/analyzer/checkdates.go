package analyzer

import (
	"strings"
	"unicode"

	"github.com/stubbedev/phpkit/codex"
	"github.com/stubbedev/phpkit/token"
)

const (
	msgInvalidDate     = "%q is not a date %s can read"
	msgInvalidDuration = "%q is not an ISO 8601 duration"

	dateMonthAt         = 5
	dateDayAt           = 8
	dateLength          = 10
	dateHourAt          = 11
	dateMinuteAt        = 14
	dateTimeLength      = 16
	dateTimeSeparators  = dateFieldSeparator + isoTime
	durationIgnored     = " ."
	durationRecurrences = "R"
)

func (a *Analyzer) constructedDate(k codex.Class, args []argument) {
	if len(args) == 0 || args[0].unpack || args[0].name != token.TextNone || args[0].typ.IsNil() || !a.reports(codes(InvalidDate, InvalidDuration)) || !a.cb.Builtin(k.Decl().File()) {
		return
	}
	switch k.Name() {
	case token.TextDateTime, token.TextDateTimeImmutable:
		if text, ok := literalMatching(args[0].typ, impossibleDate); ok {
			a.breach(InvalidDate, args[0].span, msgInvalidDate, text, k.Name())
		}
	case token.TextDateInterval:
		if text, ok := literalMatching(args[0].typ, impossibleDuration); ok {
			a.breach(InvalidDuration, args[0].span, msgInvalidDuration, text)
		}
	}
}

func impossibleDate(text string) bool {
	if len(text) < dateLength || !digitRun(text[:dateYearDigits], dateYearDigits, dateYearDigits) || text[dateMonthAt-1] != token.CharMinus || text[dateDayAt-1] != token.CharMinus {
		return false
	}
	month, monthly := twoDigits(text[dateMonthAt : dateDayAt-1])
	day, daily := twoDigits(text[dateDayAt:dateLength])
	if !monthly || !daily {
		return false
	}
	impossible := month > dateMonths || day > dateDays
	if len(text) == dateLength {
		return impossible
	}
	if len(text) != dateTimeLength || !strings.Contains(dateTimeSeparators, text[dateLength:dateHourAt]) || text[dateMinuteAt-1] != token.CharColon {
		return false
	}
	hour, hourly := twoDigits(text[dateHourAt : dateMinuteAt-1])
	minute, minutely := twoDigits(text[dateMinuteAt:])
	return hourly && minutely && (impossible || hour > dateHours+1 || minute > dateMinutes)
}

func impossibleDuration(text string) bool {
	unclear := func(r rune) bool {
		return r > unicode.MaxASCII || !token.IsDigit(byte(r)) && !token.IsLetterASCII(byte(r)) && !strings.ContainsRune(durationIgnored, r)
	}
	return !strings.ContainsFunc(text, unclear) && !strings.ContainsAny(text, durationRecurrences) && strings.Count(text, isoPeriod) <= 1 && !isoDuration(strings.Trim(text, durationIgnored))
}
