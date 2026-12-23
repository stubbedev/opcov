package analyzer

import (
	"slices"
	"strings"

	"github.com/stubbedev/phpkit/token"
)

const (
	dateNow              = "now"
	dateToday            = "today"
	dateMidnight         = "midnight"
	dateNoon             = "noon"
	dateTomorrow         = "tomorrow"
	dateYesterday        = "yesterday"
	dateUnitSec          = "sec"
	dateUnitSecs         = "secs"
	dateUnitSecond       = "second"
	dateUnitSeconds      = "seconds"
	dateUnitMin          = "min"
	dateUnitMins         = "mins"
	dateUnitMinute       = "minute"
	dateUnitMinutes      = "minutes"
	dateUnitHour         = "hour"
	dateUnitHours        = "hours"
	dateUnitDay          = "day"
	dateUnitDays         = "days"
	dateUnitWeek         = "week"
	dateUnitWeeks        = "weeks"
	dateUnitFortnight    = "fortnight"
	dateUnitFortnights   = "fortnights"
	dateUnitMonth        = "month"
	dateUnitMonths       = "months"
	dateUnitYear         = "year"
	dateUnitYears        = "years"
	isoPeriod            = "P"
	isoTime              = "T"
	dateSigns            = string(rune(token.CharPlus)) + string(rune(token.CharMinus))
	dateSeparator        = string(rune(token.CharMinus))
	dateFieldSeparator   = string(rune(token.CharSpace))
	clockSeparator       = string(rune(token.CharColon))
	xmlOpen              = string(rune(token.CharLessThan))
	xmlClose             = string(rune(token.CharGreaterThan))
	durationDateUnits    = "YMWD"
	durationTimeUnits    = "HMS"
	dateNumberDigits     = 4
	durationNumberDigits = 12
	dateYearDigits       = 4
	dateFieldDigits      = 2
	dateMonths           = 12
	dateDays             = 31
	dateHours            = 23
	dateMinutes          = 59
	zoneUTC              = "UTC"
	zoneMaxHours         = 14
	zoneQuarter          = 15
	zoneLength           = 6
	zoneHoursAt          = 1
	zoneColonAt          = 3
	zoneMinutesAt        = 4
	xmlSelfClosingSuffix = "/>"
	xmlClosingPrefix     = "</"
)

var (
	dateKeywords = []string{dateNow, dateToday, dateMidnight, dateNoon, dateTomorrow, dateYesterday}
	dateUnits    = []string{
		dateUnitSec, dateUnitSecs, dateUnitSecond, dateUnitSeconds, dateUnitMin, dateUnitMins, dateUnitMinute, dateUnitMinutes,
		dateUnitHour, dateUnitHours, dateUnitDay, dateUnitDays, dateUnitWeek, dateUnitWeeks, dateUnitFortnight, dateUnitFortnights,
		dateUnitMonth, dateUnitMonths, dateUnitYear, dateUnitYears,
	}
)

func dateText(s string) bool {
	return slices.Contains(dateKeywords, s) || relativeDate(s) || calendarDate(s)
}

func relativeDate(s string) bool {
	fields := strings.Split(s, dateFieldSeparator)
	if len(fields) == 0 || len(fields)%2 != 0 {
		return false
	}
	for i := 0; i < len(fields); i += 2 {
		number := strings.TrimLeft(fields[i], dateSigns)
		if len(fields[i])-len(number) > 1 || !digitRun(number, 1, dateNumberDigits) || !slices.Contains(dateUnits, fields[i+1]) {
			return false
		}
	}
	return true
}

func calendarDate(s string) bool {
	date, clock, timed := strings.Cut(s, dateFieldSeparator)
	if !timed {
		date, clock, timed = strings.Cut(s, isoTime)
	}
	parts := strings.Split(date, dateSeparator)
	if len(parts) != 3 || !digitRun(parts[0], dateYearDigits, dateYearDigits) || !field(parts[1], 1, dateMonths) || !field(parts[2], 1, dateDays) {
		return false
	}
	return !timed || clockTime(clock)
}

func clockTime(s string) bool {
	parts := strings.Split(s, clockSeparator)
	if len(parts) < 2 || len(parts) > 3 || !field(parts[0], 0, dateHours) {
		return false
	}
	for _, p := range parts[1:] {
		if !field(p, 0, dateMinutes) {
			return false
		}
	}
	return true
}

func field(s string, low, high int64) bool {
	n, ok := twoDigits(s)
	return ok && n >= low && n <= high
}

func twoDigits(s string) (int64, bool) {
	if !digitRun(s, dateFieldDigits, dateFieldDigits) {
		return 0, false
	}
	return int64(s[0]-token.CharDigitZero)*decimalBase + int64(s[1]-token.CharDigitZero), true
}

func digitRun(s string, least, most int) bool {
	if len(s) < least || len(s) > most {
		return false
	}
	for i := range len(s) {
		if !token.IsDigit(s[i]) {
			return false
		}
	}
	return true
}

func isoDuration(s string) bool {
	rest, ok := strings.CutPrefix(s, isoPeriod)
	if !ok {
		return false
	}
	date, clock, timed := strings.Cut(rest, isoTime)
	return durationParts(date, durationDateUnits, !timed) && (!timed || durationParts(clock, durationTimeUnits, true))
}

func durationParts(s, units string, required bool) bool {
	if s == token.TextNone {
		return !required
	}
	next := 0
	for s != token.TextNone {
		end := 0
		for end < len(s) && token.IsDigit(s[end]) {
			end++
		}
		if end == 0 || end > durationNumberDigits || end == len(s) {
			return false
		}
		at := strings.IndexByte(units[next:], s[end])
		if at < 0 {
			return false
		}
		next += at + 1
		s = s[end+1:]
	}
	return true
}

func timeZoneText(s string) bool {
	if s == zoneUTC {
		return true
	}
	if len(s) != zoneLength || strings.IndexByte(dateSigns, s[0]) < 0 || s[zoneColonAt] != token.CharColon {
		return false
	}
	minutes, ok := twoDigits(s[zoneMinutesAt:])
	return field(s[zoneHoursAt:zoneColonAt], 0, zoneMaxHours) && ok && minutes%zoneQuarter == 0 && minutes <= dateMinutes
}

func xmlDocument(s string) bool {
	body, ok := strings.CutPrefix(s, xmlOpen)
	if !ok {
		return false
	}
	if name, ok := strings.CutSuffix(body, xmlSelfClosingSuffix); ok {
		return asciiXMLName(name)
	}
	name, rest, ok := strings.Cut(body, xmlClose)
	return ok && asciiXMLName(name) && rest == xmlClosingPrefix+name+xmlClose
}
