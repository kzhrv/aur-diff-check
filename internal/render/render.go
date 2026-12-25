// Package render renders only escaped, inert diff content. Model labels remain unchanged in JSON.
package render

import (
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"unicode"
	"unicode/utf8"

	"aur-diff-check/internal/check"
)

type Printer struct {
	Out   io.Writer
	Color bool
}

func Escape(s string) string {
	var b strings.Builder
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && n == 1 {
			fmt.Fprintf(&b, "\\x%02x", s[0])
			s = s[1:]
			continue
		}
		s = s[n:]
		switch {
		case r == '\n' || r == '\t':
			b.WriteRune(r)
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029':
			fmt.Fprintf(&b, "\\u{%04x}", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Inline prevents labels and diagnostics from injecting report rows.
func Inline(s string) string {
	return strings.NewReplacer("\n", "\\n", "\t", "\\t").Replace(Escape(s))
}

func (p Printer) style(code, s string) string {
	if p.Color {
		return "\x1b[" + code + "m" + s + "\x1b[0m"
	}
	return s
}

func (p Printer) Diff(diff []byte) {
	for _, raw := range strings.Split(strings.TrimSuffix(string(diff), "\n"), "\n") {
		line := Escape(raw)
		switch {
		case strings.HasPrefix(raw, "diff --git "), strings.HasPrefix(raw, "@@"):
			line = p.style("36", line)
		case strings.HasPrefix(raw, "+"):
			line = p.style("32", line)
		case strings.HasPrefix(raw, "-"):
			line = p.style("31", line)
		}
		fmt.Fprintln(p.Out, line)
	}
}

func Percent(n float64) string { return fmt.Sprintf("%.1f%%", n*100) }

func (p Printer) Assessment(label string, diff []byte, result *check.Result, err error) {
	fmt.Fprintln(p.Out, p.style("1", "━━ "+Inline(label)+" ━━"))
	if len(diff) > 0 {
		p.Diff(diff)
	}
	if err != nil {
		fmt.Fprintln(p.Out, p.style("33", "NOT CHECKED: "+Inline(err.Error())))
		return
	}
	fmt.Fprintf(p.Out, "  %s  %s  %s\n",
		p.style("31", "suspicious: "+Percent(result.Probabilities[check.Suspicious])),
		p.style("33", "manual: "+Percent(result.Probabilities[check.Manual])),
		p.style("32", "nothing: "+Percent(result.Probabilities[check.Nothing])))
	fmt.Fprintf(p.Out, "  Model: %s", Inline(result.Model))
	if result.Confidence != nil {
		fmt.Fprintf(p.Out, "  Confidence: %.2f", *result.Confidence)
	}
	fmt.Fprintln(p.Out)
	fmt.Fprintln(p.Out, "  Diff SHA256: "+result.DiffSHA256)
	for _, warning := range result.Warnings {
		fmt.Fprintln(p.Out, "  Warning: "+Inline(warning))
	}
	fmt.Fprintln(p.Out, "  Diff-only triage. “Nothing” is not a safety certificate. Upstream sources are not audited.")
	fmt.Fprintln(p.Out)
}

type Row struct {
	Label, Status string
	Result        *check.Result
}

func (p Printer) Summary(rows []Row) {
	fmt.Fprintln(p.Out, p.style("1", "━━ Transaction summary ━━"))
	w := tabwriter.NewWriter(p.Out, 0, 4, 2, ' ', 0)
	fmt.Fprintln(w, "PACKAGE BASE\tSUSPICIOUS\tMANUAL\tNOTHING\tSTATUS")
	checked, unchanged, unknown := 0, 0, 0
	for _, row := range rows {
		if row.Result == nil {
			fmt.Fprintf(w, "%s\t—\t—\t—\t%s\n", Inline(row.Label), Inline(row.Status))
			if row.Status == "unchanged" {
				unchanged++
			} else {
				unknown++
			}
		} else {
			checked++
			fmt.Fprintf(w, "%s\t%s\t%s\t%s\tchecked\n", Inline(row.Label),
				Percent(row.Result.Probabilities[check.Suspicious]), Percent(row.Result.Probabilities[check.Manual]), Percent(row.Result.Probabilities[check.Nothing]))
		}
	}
	w.Flush()
	fmt.Fprintf(p.Out, "%d checked · %d unchanged relative to AUR_SEEN · %d not checked\n", checked, unchanged, unknown)
	fmt.Fprintln(p.Out, "Scores describe each diff, not the whole package or an overall transaction-risk probability.")
}
