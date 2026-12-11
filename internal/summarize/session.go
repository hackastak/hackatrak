package summarize

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// maxSessionRunes caps one session's clause before the ellipsis. It only
// stops a runaway prompt; an ordinary clause is well under it.
const maxSessionRunes = 160

// fillerPrefixes are stripped, repeatedly, from the start of a prompt.
var fillerPrefixes = []string{
	"can we", "can you", "could we", "could you", "would you",
	"please", "i want to", "i'd like to", "i would like to", "i need to",
	"let's", "lets",
}

// ackWords open a reply to the assistant ("perfect, now ...") and say nothing
// about the work, so they are stripped from the start of a prompt.
var ackWords = map[string]bool{
	"okay": true, "ok": true, "yes": true, "yeah": true, "yep": true,
	"no": true, "nope": true, "perfect": true, "awesome": true, "great": true,
	"thanks": true, "cool": true, "nice": true, "alright": true, "sure": true,
	"good": true, "hi": true, "hello": true, "hey": true,
}

// continuationPhrases start a prompt that only tells the assistant to carry
// on. With little after them they name no purpose and are skipped.
var continuationPhrases = []string{
	"go ahead", "continue", "proceed", "do it", "keep going", "carry on",
	"sounds good", "looks good", "that works", "go for it",
}

// vagueOpeners start a sentence that points at something instead of naming
// it, so the sentence after it is needed to say what the session was for.
var vagueOpeners = map[string]bool{
	"something": true, "this": true, "that": true, "it": true,
	"these": true, "those": true, "there": true, "here": true,
}

var (
	slashCommand  = regexp.MustCompile(`^/[A-Za-z0-9:_.-]+$`)
	sentenceBreak = regexp.MustCompile(`\n|[.?!](?:\s|$)`)
)

// condenseSessions names every session by its first meaningful prompt, in
// order. Each clause is redacted and stripped of filler and replies like
// "okay"; prompts that only say "go ahead" are skipped. A clause is the first
// sentence, plus the next when the first only points at something ("something
// I want to look at"). Repeated clauses count once. No usable prompt in any
// session gives nil.
func condenseSessions(sessions []Session) []string {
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
	return lines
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

// cleanPrompt is the prompt's clause, or "" when it names no purpose.
func cleanPrompt(prompt string) string {
	text := stripLead(strings.ReplaceAll(prompt, "’", "'"))
	if text == "" || isContinuation(text) {
		return ""
	}
	return capRunes(lowerFirst(leadClause(text)))
}

// stripLead removes filler and replies from the start until neither is left.
func stripLead(s string) string {
	for {
		before := s
		s = stripFiller(s)
		first, rest, _ := strings.Cut(strings.TrimSpace(s), " ")
		if ackWords[strings.ToLower(strings.Trim(first, ",.!?:;"))] {
			s = rest
		}
		if s == before {
			return strings.TrimSpace(s)
		}
	}
}

func isContinuation(text string) bool {
	lower := strings.ToLower(strings.Trim(text, " ,.!?:;"))
	if len(strings.Fields(lower)) >= 10 {
		return false
	}
	for _, phrase := range continuationPhrases {
		if strings.HasPrefix(lower, phrase) {
			return true
		}
	}
	return false
}

// leadClause is the first sentence of text. While the sentence just taken
// opens vaguely, the next one is added, up to the rune cap.
func leadClause(text string) string {
	var sentences []string
	for _, part := range sentenceBreak.Split(text, -1) {
		if part = strings.Join(strings.Fields(part), " "); part != "" {
			sentences = append(sentences, strings.TrimRight(part, ".?!"))
		}
	}
	if len(sentences) == 0 {
		return ""
	}
	clause := sentences[0]
	for i := 1; i < len(sentences) && isVague(sentences[i-1]) && len([]rune(clause)) < maxSessionRunes; i++ {
		clause += ". " + sentences[i]
	}
	return clause
}

func isVague(sentence string) bool {
	first, _, _ := strings.Cut(sentence, " ")
	return vagueOpeners[strings.ToLower(strings.Trim(first, ",:;"))]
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
