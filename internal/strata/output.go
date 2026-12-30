package strata

import (
	"regexp"
	"strings"
)

var percent = regexp.MustCompile(`(\d+)(?:\.\d+)?\s?%`)

// Progress turns a line Strata prints while it starts into a few plain words
// for the status under the chats, or "" if it says nothing new.
func Progress(line string) string {
	low := strings.ToLower(line)
	done := ""
	if m := percent.FindStringSubmatch(line); m != nil && m[1] != "100" {
		done = " " + m[1] + "%"
	}
	switch {
	case strings.Contains(low, "getting the one for") || strings.Contains(low, "downloading the engine"):
		return "Downloading the Strata engine…" + done
	case strings.Contains(low, "downloading"):
		return "Downloading what Strata needs…" + done
	case strings.Contains(low, "preparing"):
		return "Preparing the model for Strata, only this once…"
	case Loading(line):
		return "Loading the model with Strata…"
	}
	return ""
}

// Loading reports whether a line says that everything is downloaded and the
// model itself is being loaded.
func Loading(line string) bool {
	return strings.Contains(strings.ToLower(line), "loading the model")
}

// Reason finds why Strata stopped in what it printed.
func Reason(lines []string) string {
	for i := len(lines) - 1; i >= 0; i-- {
		l := strings.TrimSpace(lines[i])
		if said, ok := strings.CutPrefix(l, "strata: "); ok {
			return said
		}
		if said, ok := strings.CutPrefix(l, "[X] "); ok {
			return said
		}
	}
	return ""
}
