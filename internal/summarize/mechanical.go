package summarize

import (
	"regexp"
	"strings"
)

// conventionalPrefix matches a conventional-commit type prefix. The remainder
// has to be non-empty or the prefix stays — "fix:" alone is still a subject.
var conventionalPrefix = regexp.MustCompile(`^(?i)(?:feat|fix|docs|style|refactor|perf|test|chore|build|ci|revert)(?:\([^)]+\))?!?:\s+`)

// MechanicalSummarizer condenses commit subjects into one readable line.
// The zero value is ready to use. TicketRegex is the config ticket_regex;
// empty means no ticket is extracted. A day with no usable subject falls
// back to the file-touch text.
type MechanicalSummarizer struct {
	TicketRegex string
}

// Summarize joins cleaned commit subjects in caller order.
//
// A subject is trimmed, internal whitespace is collapsed, and one trailing
// period is removed so the clause can sit after a colon. Conventional type
// prefixes are stripped. Merge commits and empty subjects are dropped.
// A repeated subject, compared case-insensitively, keeps the first wording.
// Nothing is omitted: the first item is Line and the rest are Details, one
// per nested bullet. When nothing usable remains, the line is the file-touch
// fallback. Ticket is the first ticket_regex match, branch
// before commit message, and empty when nothing matches. The input day is
// not modified. An invalid TicketRegex is an error and returns a zero Summary.
func (m MechanicalSummarizer) Summarize(day Day) (Summary, error) {
	ticket, err := extractTicket(m.TicketRegex, day)
	if err != nil {
		return Summary{}, err
	}
	items := condenseSessions(day.Sessions)
	if len(items) == 0 {
		items = condenseSubjects(day.Commits)
	}
	if len(items) == 0 {
		return Summary{Line: fileFallback(day.FileCount, day.FileSample), Ticket: ticket}, nil
	}
	return Summary{Line: items[0], Details: items[1:], Ticket: ticket}, nil
}

func condenseSubjects(commits []Commit) []string {
	kept := make([]string, 0, len(commits))
	seen := make(map[string]struct{}, len(commits))
	for _, commit := range commits {
		subject, ok := cleanSubject(commit.Subject)
		if !ok {
			continue
		}
		key := strings.ToLower(subject)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		kept = append(kept, subject)
	}
	return kept
}

func cleanSubject(raw string) (string, bool) {
	subject := strings.Join(strings.Fields(raw), " ")
	subject = strings.TrimSuffix(subject, ".")
	subject = strings.TrimSpace(subject)
	if subject == "" || isMergeSubject(subject) {
		return "", false
	}
	if rest := conventionalPrefix.ReplaceAllString(subject, ""); rest != "" && rest != subject {
		subject = strings.TrimSpace(rest)
	}
	if subject == "" || isMergeSubject(subject) {
		return "", false
	}
	return subject, true
}

func isMergeSubject(subject string) bool {
	folded := strings.ToLower(subject)
	return strings.HasPrefix(folded, "merge branch ") ||
		strings.HasPrefix(folded, "merge pull request ") ||
		strings.HasPrefix(folded, "merge remote-tracking branch ")
}
