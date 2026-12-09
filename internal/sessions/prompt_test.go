package sessions

import "testing"

func TestCleanClaudePrompt(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
		keep bool
	}{
		{"plain", "  Add a parser  ", "Add a parser", true},
		{"empty", "   ", "", false},
		{"system reminder stripped", "Fix it\n<system-reminder>x\ny</system-reminder>", "Fix it", true},
		{"system reminder only", "<system-reminder>x</system-reminder>", "", false},
		{"pasted only", `<pasted_content id="a">log</pasted_content>`, "", false},
		{"pasted with words", "Why does this fail?\n<pasted_content id=\"a\">log</pasted_content>", "Why does this fail?", true},
		{"command name first", "<command-name>/what-next</command-name>\n<command-message>what-next</command-message>\n<command-args></command-args>", "/what-next", true},
		{"command message first with args", "<command-message>x</command-message>\n<command-name>/blog-draft</command-name>\n<command-args>seo tips</command-args>", "/blog-draft seo tips", true},
		{"housekeeping command", "<command-name>/model</command-name>", "", false},
		{"housekeeping clear", "<command-name>/clear</command-name><command-args></command-args>", "", false},
		{"local stdout", "<local-command-stdout>Set model</local-command-stdout>", "", false},
		{"local caveat", "<local-command-caveat>Caveat</local-command-caveat>", "", false},
		{"bash input", "<bash-input>ls</bash-input>", "", false},
		{"bash stdout", "<bash-stdout>a</bash-stdout><bash-stderr></bash-stderr>", "", false},
		{"task notification", "<task-notification><task-id>1</task-id></task-notification>", "", false},
		{"tools summary", "<tools-used-before-summary>x</tools-used-before-summary>", "", false},
		{"interrupted", "[Request interrupted by user for tool use]", "", false},
		{"skill already loaded", "Skill /draft-commit is already loaded above; instructions unchanged.", "", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, keep := cleanClaudePrompt(tc.in)
			if got != tc.want || keep != tc.keep {
				t.Fatalf("cleanClaudePrompt(%q) = (%q, %v), want (%q, %v)", tc.in, got, keep, tc.want, tc.keep)
			}
		})
	}
}

func TestCleanPiPrompt(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
		keep bool
	}{
		{"plain", "Brainstorm", "Brainstorm", true},
		{"empty", "", "", false},
		{"skill with args", "<skill name=\"blog-draft\" location=\"/s\">\nbody\n</skill>\n\nwrite it", "/blog-draft write it", true},
		{"skill without args", `<skill name="what-next" location="/s">body</skill>`, "/what-next", true},
		{"unterminated skill", `<skill name="x" location="/s">body`, "/x", true},
		{"system reminder stripped", "Go\n<system-reminder>x</system-reminder>", "Go", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, keep := cleanPiPrompt(tc.in)
			if got != tc.want || keep != tc.keep {
				t.Fatalf("cleanPiPrompt(%q) = (%q, %v), want (%q, %v)", tc.in, got, keep, tc.want, tc.keep)
			}
		})
	}
}
