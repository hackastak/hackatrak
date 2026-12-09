package sessions

import (
	"regexp"
	"strings"
)

var (
	systemReminderRe = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>`)
	pastedContentRe  = regexp.MustCompile(`(?s)<pasted_content\b[^>]*>.*?</pasted_content>`)
	commandNameRe    = regexp.MustCompile(`<command-name>\s*(.*?)\s*</command-name>`)
	commandArgsRe    = regexp.MustCompile(`(?s)<command-args>(.*?)</command-args>`)
	piSkillRe        = regexp.MustCompile(`(?s)^<skill\s+name="([^"]+)"[^>]*>`)
)

// claudeNoisePrefixes start a user record that is harness output, not
// something the user asked for.
var claudeNoisePrefixes = []string{
	"<local-command-",
	"<bash-input>",
	"<bash-stdout>",
	"<bash-stderr>",
	"<task-notification>",
	"<tools-used-before-summary>",
	"[Request interrupted",
}

// housekeepingCommands are built-in slash commands that change the session,
// not the work. They never become a prompt.
var housekeepingCommands = map[string]struct{}{
	"/clear": {}, "/compact": {}, "/model": {}, "/config": {}, "/resume": {},
	"/login": {}, "/logout": {}, "/exit": {}, "/help": {}, "/status": {},
	"/cost": {}, "/fast": {}, "/permissions": {}, "/context": {}, "/doctor": {},
	"/theme": {}, "/vim": {}, "/effort": {}, "/mcp": {}, "/terminal-setup": {},
}

// cleanClaudePrompt reduces a Claude Code user message to what the user
// asked. It reports false when nothing meaningful is left.
//
// Slash-command records become "/name args". System reminders and pasted
// blocks are removed. Harness output, interruptions, and skill-reload
// notices are dropped whole.
func cleanClaudePrompt(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}
	if m := commandNameRe.FindStringSubmatch(s); m != nil {
		return slashCommand(m[1], commandArgs(s))
	}
	for _, p := range claudeNoisePrefixes {
		if strings.HasPrefix(s, p) {
			return "", false
		}
	}
	if strings.HasPrefix(s, "Skill ") && strings.Contains(s, "is already loaded") {
		return "", false
	}
	return stripBlocks(s)
}

// cleanPiPrompt reduces a Pi user message to what the user asked. A skill
// invocation, which Pi inlines as <skill name="x">body</skill> args,
// becomes "/x args".
func cleanPiPrompt(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if m := piSkillRe.FindStringSubmatch(s); m != nil {
		args := ""
		if end := strings.Index(s, "</skill>"); end >= 0 {
			args, _ = stripBlocks(s[end+len("</skill>"):])
		}
		return slashCommand("/"+m[1], args)
	}
	return stripBlocks(s)
}

func commandArgs(s string) string {
	if m := commandArgsRe.FindStringSubmatch(s); m != nil {
		return strings.TrimSpace(m[1])
	}
	return ""
}

func slashCommand(name, args string) (string, bool) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", false
	}
	if !strings.HasPrefix(name, "/") {
		name = "/" + name
	}
	if _, skip := housekeepingCommands[name]; skip {
		return "", false
	}
	if args = strings.TrimSpace(args); args != "" {
		return name + " " + args, true
	}
	return name, true
}

func stripBlocks(s string) (string, bool) {
	s = systemReminderRe.ReplaceAllString(s, "")
	s = pastedContentRe.ReplaceAllString(s, "")
	s = strings.TrimSpace(s)
	return s, s != ""
}
