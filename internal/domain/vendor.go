package domain

import (
	"errors"
	"regexp"
	"strings"
)

// The same patterns as the CHECK constraints on vendors.
var (
	gstinRe = regexp.MustCompile(`^[0-9]{2}[A-Z]{5}[0-9]{4}[A-Z][1-9A-Z]Z[0-9A-Z]$`)
	panRe   = regexp.MustCompile(`^[A-Z]{5}[0-9]{4}[A-Z]$`)
)

// CheckTaxIDs normalises and checks a vendor's GSTIN and PAN (both
// optional). Characters 3–12 of a GSTIN are the holder's PAN, so a PAN is
// filled in from the GSTIN, and a PAN that differs from it is refused.
func CheckTaxIDs(gstin, pan string) (string, string, error) {
	gstin = strings.ToUpper(strings.TrimSpace(gstin))
	pan = strings.ToUpper(strings.TrimSpace(pan))
	if gstin != "" && !gstinRe.MatchString(gstin) {
		return "", "", errors.New("a GSTIN has 15 characters, like 06AABCJ1234K1Z5")
	}
	if pan != "" && !panRe.MatchString(pan) {
		return "", "", errors.New("a PAN has 10 characters, like AABCJ1234K")
	}
	if gstin != "" {
		if pan != "" && pan != gstin[2:12] {
			return "", "", errors.New("the PAN does not match the one inside the GSTIN")
		}
		pan = gstin[2:12]
	}
	return gstin, pan, nil
}
