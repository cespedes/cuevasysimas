package people

import "strings"

// NormalizePhone turns what a person typed into the digits of the international number, with no plus and
// no zeros in front, which is also how Telegram says the phone of a contact. A number written with a plus or
// with 00 is international as it is; one with no prefix is taken as a number of defaultCountry (the digits
// of its calling code, "34" for Spain) if it is short enough to be national. It says false for what is not
// a phone: other characters than digits, spaces, dots, dashes and brackets, or too few or too many digits.
func NormalizePhone(input, defaultCountry string) (string, bool) {
	s := strings.TrimSpace(input)
	international := strings.HasPrefix(s, "+")
	s = strings.TrimPrefix(s, "+")
	var digits strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			digits.WriteRune(r)
		case r == ' ' || r == '.' || r == '-' || r == '(' || r == ')':
		default:
			return "", false
		}
	}
	d := digits.String()
	if !international && strings.HasPrefix(d, "00") {
		d, international = strings.TrimLeft(d, "0"), true
	}
	if !international && defaultCountry != "" && len(d) >= 6 && len(d) <= 10 {
		d = defaultCountry + d
	}
	if len(d) < 7 || len(d) > 15 {
		return "", false
	}
	return d, true
}

// samePhone says whether the phone that Telegram gives for a contact is the one that was typed. Telegram
// gives the international number with or without a plus.
func samePhone(typed, fromTelegram string) bool {
	d := strings.TrimLeft(strings.TrimSpace(fromTelegram), "+")
	return d != "" && d == typed
}
