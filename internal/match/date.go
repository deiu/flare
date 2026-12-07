package match

import "github.com/deiu/flare/internal/feed"

// isDateValue reports whether s, a whole event value of a record, is a
// calendar date: YYYY.MM.DD, YYYY-MM-DD or YYYY/MM/DD, which a non-digit and
// more text may follow (the Cursor CLI build "2025.09.17-25b418f"), or
// MM/DD/YYYY or DD/MM/YYYY (the Cursor server fix "03/31/2026"). A record
// with such a value names a version line that counts in dates, so it is not
// about a product whose versions do not (design 2026-12-07, goal 1).
//
// The month and the day have two digits each, and the year is 1990 to 2099.
// The narrow form is on purpose: a value read as a date makes a range a miss,
// so a value that may be an ordinary version ("2024.1.1") stays one, and a
// real flaw is never hidden by a guess (docs/conventions/hide-only-on-evidence.md).
func isDateValue(s string) bool {
	if len(s) >= 10 && digits(s[:4]) && (s[4] == '.' || s[4] == '-' || s[4] == '/') &&
		digits(s[5:7]) && s[7] == s[4] && digits(s[8:10]) {
		if len(s) > 10 && isDigit(s[10]) {
			return false
		}
		return validDate(atoi(s[:4]), atoi(s[5:7]), atoi(s[8:10]))
	}
	if len(s) == 10 && digits(s[:2]) && s[2] == '/' && digits(s[3:5]) && s[5] == '/' && digits(s[6:]) {
		a, b, y := atoi(s[:2]), atoi(s[3:5]), atoi(s[6:])
		return validDate(y, a, b) || validDate(y, b, a)
	}
	return false
}

// startsWithYear reports whether the first run of digits of v is a year
// from 1990 to 2099, as in the calendar version "2024.3.1". A product with
// such versions may name a fix by its date, so a date bound is compared with
// it as a version. "20240101" does not start with a year: its first run has
// more than four digits.
func startsWithYear(v string) bool {
	i := 0
	for i < len(v) && !isDigit(v[i]) {
		i++
	}
	j := i
	for j < len(v) && isDigit(v[j]) {
		j++
	}
	if j-i != 4 {
		return false
	}
	y := atoi(v[i:j])
	return y >= 1990 && y <= 2099
}

// dateOfOtherLine reports whether the event value f is a date that cannot be
// a version of the line of installed: f is a date, installed does not start
// with a year, and the record is of a Mac app. Only a Mac app's CVE List
// record names a CLI build or a server fix by its date. In a package
// ecosystem an event value is a published version of the same package, so a
// date there means that the package moved to calendar versions, and an
// install from before the move is still affected (review of 2026-12-07).
func dateOfOtherLine(ecosystem, f, installed string) bool {
	return ecosystem == feed.EcoMacApp && isDateValue(f) && !startsWithYear(installed)
}

// NamesFixOfOtherLine reports whether a fixed version of the list is a date
// of another version line for installed. Such a date says nothing about a fix
// of this line, so a finding whose only fixed versions are such dates has an
// unknown fix, not a proven "no fix".
func NamesFixOfOtherLine(ecosystem, installed string, fixed []string) bool {
	for _, f := range fixed {
		if dateOfOtherLine(ecosystem, eventValue(f), installed) {
			return true
		}
	}
	return false
}

func validDate(y, m, d int) bool {
	return y >= 1990 && y <= 2099 && m >= 1 && m <= 12 && d >= 1 && d <= 31
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isDigit(s[i]) {
			return false
		}
	}
	return s != ""
}

// atoi reads a string that digits has accepted; it holds at most four digits.
func atoi(s string) int {
	n := 0
	for i := 0; i < len(s); i++ {
		n = n*10 + int(s[i]-'0')
	}
	return n
}
