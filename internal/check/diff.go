package check

import (
	"errors"
	"regexp"
	"strconv"
	"strings"
)

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)
var commitEnvelope = regexp.MustCompile(`^(?:commit [0-9a-f]{40,64}(?: |$)|From [0-9a-f]{40,64} Mon Sep )`)

// ValidateDiff accepts one net unified/Git diff (which may cover many files),
// not git log/show history containing commit envelopes or concatenated mail patches.
func ValidateDiff(data []byte) error {
	bad := errors.New("expected one complete unified/Git diff, not prose, truncated hunks or commit history")
	if len(data) == 0 || !validText(data) {
		return bad
	}
	lines := strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	oldLeft, newLeft := 0, 0
	inHunk, file, changed, oldHeader := false, false, false, false
	for _, line := range lines {
		if inHunk {
			if strings.HasPrefix(line, "\\ No newline at end of file") {
				continue
			}
			if oldLeft > 0 || newLeft > 0 {
				if line == "" {
					return bad
				}
				switch line[0] {
				case ' ':
					oldLeft--
					newLeft--
				case '-':
					oldLeft--
				case '+':
					newLeft--
				default:
					return bad
				}
				if oldLeft < 0 || newLeft < 0 {
					return bad
				}
				continue
			}
			inHunk = false
		}
		if commitEnvelope.MatchString(line) {
			return bad
		}
		switch {
		case strings.HasPrefix(line, "diff --git "):
			file, oldHeader = true, false
		case strings.HasPrefix(line, "--- "):
			oldHeader = true
		case strings.HasPrefix(line, "+++ "):
			if !oldHeader {
				return bad
			}
			file = true
		case strings.HasPrefix(line, "@@ "):
			match := hunkHeader.FindStringSubmatch(line)
			if !file || match == nil {
				return bad
			}
			oldLeft, newLeft = 1, 1
			if match[2] != "" {
				oldLeft, _ = strconv.Atoi(match[2])
			}
			if match[4] != "" {
				newLeft, _ = strconv.Atoi(match[4])
			}
			if oldLeft < 0 || newLeft < 0 {
				return bad
			}
			inHunk, changed = true, true
		case file && (strings.HasPrefix(line, "Binary files ") || strings.HasPrefix(line, "GIT binary patch") ||
			strings.HasPrefix(line, "new file mode ") || strings.HasPrefix(line, "deleted file mode ") ||
			strings.HasPrefix(line, "old mode ") || strings.HasPrefix(line, "new mode ") ||
			strings.HasPrefix(line, "rename from ") || strings.HasPrefix(line, "rename to ")):
			changed = true
		case file && (strings.HasPrefix(line, "index ") || strings.HasPrefix(line, "similarity index ") ||
			strings.HasPrefix(line, "dissimilarity index ") || strings.HasPrefix(line, "copy from ") ||
			strings.HasPrefix(line, "copy to ") || strings.HasPrefix(line, "\\ No newline at end of file") || line == ""):
		default:
			// Binary patch bodies aren't assessed as executable source, but may be supplied
			// as text. Reject them instead of silently pretending to inspect encoded bytes.
			return bad
		}
	}
	if oldLeft != 0 || newLeft != 0 || !file || !changed {
		return bad
	}
	return nil
}
