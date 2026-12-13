package sync

import (
	"strings"
	"unicode"

	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

const maxSlugLen = 40

// Slugify transforme un nom d'organisation en identifiant de namespace : minuscules ASCII,
// chiffres et tirets, accents retirés (« Société Générale » → « societe-generale »).
func Slugify(name string) string {
	folded, _, _ := transform.String(transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC), name)
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(folded) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
		case !dash && b.Len() > 0:
			b.WriteByte('-')
			dash = true
		}
	}
	s := strings.Trim(b.String(), "-")
	if len(s) > maxSlugLen {
		s = strings.Trim(s[:maxSlugLen], "-")
	}
	if s == "" {
		return "org"
	}
	return s
}

// UniqueSlug garantit un slug libre : en cas de collision, il ajoute la fin de l'identifiant
// Zitadel, stable et unique.
func UniqueSlug(base, zitadelID string, used map[string]bool) string {
	if !used[base] {
		return base
	}
	suffix := zitadelID
	if len(suffix) > 6 {
		suffix = suffix[len(suffix)-6:]
	}
	return base + "-" + suffix
}
