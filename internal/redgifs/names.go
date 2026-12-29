package redgifs

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// A clip's ID is two adjectives and an animal, "happysampleotter". Files carry
// it in lower case or as "HappySampleOtter".
var (
	linkRE  = regexp.MustCompile(`(?i)redgifs\.com/(?:watch|ifr)/([a-z]+)`)
	siteRE  = regexp.MustCompile(`(?i)\b(?:www[ .])?redgifs(?:[ .]com)?\b`)
	camelRE = regexp.MustCompile(`^(?:[A-Z][a-z]+){3,}$`)
	lowerRE = regexp.MustCompile(`^[a-z]+$`)
	wordRE  = regexp.MustCompile(`\p{L}+`)
	// What the site and downloaders put after the ID.
	suffixes = []string{"mobile", "silent", "hd", "sd", "large", "small", "poster", "p"}
)

const (
	minID  = 12 // the shortest IDs seen have 12 letters
	maxIDs = 3  // lookups for one name
)

func isLower(w string) bool { return len(w) >= minID && lowerRE.MatchString(w) }

// IDs returns what may be a clip's ID in a file name or link. Only the site can
// tell for certain.
func IDs(name string) []string {
	if m := linkRE.FindStringSubmatch(name); m != nil {
		return []string{strings.ToLower(m[1])}
	}
	name = strings.ReplaceAll(name, "_", " ")
	ours := siteRE.MatchString(name)
	var ids []string
	add := func(w string) {
		if w = strings.ToLower(w); len(ids) < maxIDs && !slices.Contains(ids, w) {
			ids = append(ids, w)
		}
	}
	spans := wordRE.FindAllStringIndex(name, -1)
	last := len(spans) - 1
	for last > 0 && slices.Contains(suffixes, strings.ToLower(name[spans[last][0]:spans[last][1]])) {
		last--
	}
	for i, s := range spans {
		w := name[s[0]:s[1]]
		bracketed := s[0] > 0 && s[1] < len(name) && strings.ContainsRune("[(", rune(name[s[0]-1])) && strings.ContainsRune("])", rune(name[s[1]]))
		if len(w) >= minID && camelRE.MatchString(w) || isLower(w) && (ours || bracketed || i == last) {
			add(w)
		}
	}
	return ids
}

// Wanted returns the words to search for in "redgifs some words", or nothing
// when the site is not named: titles there are too vague to match files by.
func Wanted(name string) string {
	if !siteRE.MatchString(name) || linkRE.MatchString(name) {
		return ""
	}
	return strings.Join(wordRE.FindAllString(siteRE.ReplaceAllString(name, " "), -1), " ")
}

var (
	tagRE  = regexp.MustCompile(`\[[^\]]*\]|\(\s*\)`)
	dateRE = regexp.MustCompile(`\b\d{4}-?\d\d-?\d\d\b`)
)

// FileTitle returns the title in a file's name next to the clip's ID, or
// nothing when there is less than a phrase.
func FileTitle(file, id string) string {
	name := strings.TrimSuffix(path.Base(file), path.Ext(file))
	at := strings.Index(strings.ToLower(name), id)
	if at < 0 || at+len(id) > len(name) {
		return ""
	}
	name = strings.ReplaceAll(name[:at]+" "+name[at+len(id):], "_", " ")
	for _, re := range []*regexp.Regexp{tagRE, siteRE, dateRE} {
		name = re.ReplaceAllString(name, " ")
	}
	name = strings.Trim(strings.Join(strings.Fields(name), " "), " -–.[(")
	if len(wordRE.FindAllString(name, -1)) < 3 {
		return ""
	}
	return name
}
