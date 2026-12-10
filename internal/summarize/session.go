package summarize

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	// maxSessionLines is how many sessions a line names before "+N more".
	maxSessionLines = 3
	// maxSessionRunes caps one session's clause before the ellipsis.
	maxSessionRunes = 70
)

// fillerPrefixes are stripped, repeatedly, from the start of a prompt.
var fillerPrefixes = []string{
	"can we", "can you", "could we", "could you", "would you",
	"please", "i want to", "i'd like to", "i would like to", "i need to",
	"let's", "lets",
}

var (
	slashCommand  = regexp.MustCompile(`^/[A-Za-z0-9:_.-]+$`)
	sentenceBreak = regexp.MustCompile(`\n|[.?!](?:\s|$)`)
)

// condenseSessions names up to three sessions by their first meaningful
// prompt, joined with "; ", then " (+N more)". Each clause is redacted,
// stripped of filler, cut at its first sentence, and capped near 70 runes.
// Repeated clauses count once. No usable prompt in any session gives "".
func condenseSessions(sessions []Session) string {
	var lines []string
	seen := map[string]struct{}{}
	for _, s := range sessions {
		line := sessionClause(s.Prompts)
		if line == "" {
			continue
		}
		key := strings.ToLower(line)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) <= maxSessionLines {
		return strings.Join(lines, "; ")
	}
	return fmt.Sprintf("%s (+%d more)", strings.Join(lines[:maxSessionLines], "; "), len(lines)-maxSessionLines)
}

// sessionClause is one session's clause. A slash command with arguments is
// used as written; one with no arguments defers to the next prompt, or is
// used alone when nothing follows.
func sessionClause(prompts []string) string {
	var bareCommand string
	for _, raw := range prompts {
		prompt := strings.TrimSpace(redactSecrets(raw))
		if prompt == "" {
			continue
		}
		if cmd, args, ok := splitCommand(prompt); ok {
			if args != "" {
				return capRunes(firstSentence(cmd + " " + args))
			}
			if bareCommand == "" {
				bareCommand = cmd
			}
			continue
		}
		if clause := cleanPrompt(prompt); clause != "" {
			return clause
		}
	}
	return bareCommand
}

// splitCommand reports whether prompt starts with a slash command, and
// returns the command and its arguments.
func splitCommand(prompt string) (string, string, bool) {
	first, rest, _ := strings.Cut(prompt, " ")
	if !slashCommand.MatchString(first) {
		return "", "", false
	}
	return first, strings.Join(strings.Fields(rest), " "), true
}

func cleanPrompt(prompt string) string {
	clause := firstSentence(stripFiller(strings.ReplaceAll(prompt, "’", "'")))
	clause = lowerFirst(clause)
	return capRunes(clause)
}

func stripFiller(s string) string {
	for {
		s = strings.TrimLeft(s, " \t,:;-")
		lower := strings.ToLower(s)
		stripped := false
		for _, filler := range fillerPrefixes {
			if strings.HasPrefix(lower, filler+" ") || strings.HasPrefix(lower, filler+",") {
				s = s[len(filler):]
				stripped = true
				break
			}
		}
		if !stripped {
			return s
		}
	}
}

// firstSentence cuts at the first newline or sentence-ending punctuation
// followed by a space, collapses whitespace, and drops a trailing period.
func firstSentence(s string) string {
	if loc := sentenceBreak.FindStringIndex(s); loc != nil {
		s = s[:loc[0]]
	}
	s = strings.Join(strings.Fields(s), " ")
	return strings.TrimRight(s, ".?!")
}

// lowerFirst lowercases a leading capital unless the first word should keep
// its case: the pronoun I (and I'm, I've), or a word with another capital
// in it (an acronym like API, or a name like GitHub).
func lowerFirst(s string) string {
	word, _, _ := strings.Cut(s, " ")
	first, size := utf8.DecodeRuneInString(word)
	if size == 0 || !unicode.IsUpper(first) {
		return s
	}
	if word == "I" || strings.HasPrefix(word, "I'") {
		return s
	}
	for _, r := range word[size:] {
		if unicode.IsUpper(r) {
			return s
		}
	}
	return string(unicode.ToLower(first)) + s[size:]
}

// capRunes keeps at most maxSessionRunes runes, backing up to a word
// boundary, and marks a cut with an ellipsis.
func capRunes(s string) string {
	runes := []rune(s)
	if len(runes) <= maxSessionRunes {
		return s
	}
	cut := maxSessionRunes
	if !unicode.IsSpace(runes[cut]) {
		for i := cut - 1; i > 0; i-- {
			if unicode.IsSpace(runes[i]) {
				cut = i
				break
			}
		}
	}
	return strings.TrimSpace(string(runes[:cut])) + "…"
}
