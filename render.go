package main

import (
	"fmt"
	"io"
	"math"
	"strings"
	"unicode/utf8"
)

// FormatMs renders milliseconds as m:ss.t, or "-" when there is no data.
func FormatMs(ms float64) string {
	if math.IsNaN(ms) || math.IsInf(ms, 0) {
		return "-"
	}
	tenths := int64(math.Round(ms / 100))
	m := tenths / 600
	s := (tenths % 600) / 10
	t := tenths % 10
	return fmt.Sprintf("%d:%02d.%d", m, s, t)
}

// FormatDiffMs renders a signed difference such as "-0:30.8" or "+1:02.0".
func FormatDiffMs(ms float64) string {
	if math.Round(ms/100) == 0 {
		return "0:00.0"
	}
	sign := "+"
	if ms < 0 {
		sign = "-"
		ms = -ms
	}
	return sign + FormatMs(ms)
}

// pick returns the mean or the median of a summary.
func pick(s Summary, stat string) float64 {
	if stat == "median" {
		return s.MedianMs
	}
	return s.MeanMs
}

// RenderTable draws an ASCII table with left-aligned columns.
func RenderTable(w io.Writer, headers []string, rows [][]string) {
	widths := make([]int, len(headers))
	for i, h := range headers {
		widths[i] = utf8.RuneCountInString(h)
	}
	for _, r := range rows {
		for i, c := range r {
			if n := utf8.RuneCountInString(c); i < len(widths) && n > widths[i] {
				widths[i] = n
			}
		}
	}
	line := func(cells []string) {
		parts := make([]string, len(widths))
		for i := range widths {
			c := ""
			if i < len(cells) {
				c = cells[i]
			}
			parts[i] = c + strings.Repeat(" ", widths[i]-utf8.RuneCountInString(c))
		}
		fmt.Fprintln(w, "| "+strings.Join(parts, " | ")+" |")
	}
	sep := make([]string, len(widths))
	for i, n := range widths {
		sep[i] = strings.Repeat("-", n+2)
	}
	rule := "+" + strings.Join(sep, "+") + "+"
	fmt.Fprintln(w, rule)
	line(headers)
	fmt.Fprintln(w, rule)
	for _, r := range rows {
		line(r)
	}
	fmt.Fprintln(w, rule)
}

func percent(n, total int) string {
	if total == 0 {
		return "0.0%"
	}
	return fmt.Sprintf("%.1f%%", 100*float64(n)/float64(total))
}

// RenderComparison prints the timing table and the death distribution.
// stat is "mean" or "median".
func RenderComparison(w io.Writer, c *Comparison, stat string) {
	a, b := c.Players[0], c.Players[1]
	if stat != "median" {
		stat = "mean"
	}
	fmt.Fprintf(w, "MCSR Ranked: %s vs %s\n", a.Nickname, b.Nickname)
	fmt.Fprintf(w, "Matches analysed: %d vs %d (skipped %d vs %d, own forfeits %d vs %d). Statistic: %s.\n",
		a.MatchesAnalyzed, b.MatchesAnalyzed, a.MatchesSkipped, b.MatchesSkipped, a.Forfeits, b.Forfeits, stat)
	if c.Offline {
		fmt.Fprintln(w, "Offline mode: using bundled sample data and cached matches only.")
	}
	if h := c.HeadToHead; h != nil {
		if h.Total == 0 {
			fmt.Fprintf(w, "Head-to-head, season %d (ranked): no matches between them yet.\n", h.Season)
		} else {
			fmt.Fprintf(w, "Head-to-head, season %d (ranked): %s %d - %d %s", h.Season, a.Nickname, h.WinsA, h.WinsB, b.Nickname)
			if h.Draws > 0 {
				fmt.Fprintf(w, " (%d draws)", h.Draws)
			}
			fmt.Fprintf(w, " over %d matches.\n", h.Total)
		}
	}
	fmt.Fprintln(w)

	rows := [][]string{}
	for _, info := range c.Metrics {
		sa := a.Metrics[Metric(info.Key)]
		sb := b.Metrics[Metric(info.Key)]
		row := []string{info.Label, cell(sa, stat), cell(sb, stat), "-", "-"}
		if sa.N > 0 && sb.N > 0 {
			va, vb := pick(sa, stat), pick(sb, stat)
			row[3] = FormatDiffMs(va - vb)
			switch {
			case math.Round(va/100) == math.Round(vb/100):
				row[4] = "tie"
			case va < vb:
				row[4] = a.Nickname
			default:
				row[4] = b.Nickname
			}
		}
		rows = append(rows, row)
	}
	fmt.Fprintf(w, "Split times (%s; n = matches that reached the event)\n", stat)
	RenderTable(w, []string{"Metric", a.Nickname, b.Nickname, "Diff (A-B)", "Faster"}, rows)

	if da, db := a.DeathExcludedTotal(), b.DeathExcludedTotal(); da > 0 || db > 0 {
		fmt.Fprintf(w, "Note: a split time is left out for a run that had a death in that split (values left out: %s %d, %s %d).\n",
			a.Nickname, da, b.Nickname, db)
	}
	ea := a.FortressFirst + a.FortressSoon
	eb := b.FortressFirst + b.FortressSoon
	if ea > 0 || eb > 0 {
		fmt.Fprintf(w, "Note: runs where the fortress came before the bastion, or within %ds after it, were left out of the fortress average (%s %d, %s %d); those where it came before the bastion were also left out of the bastion average.\n",
			c.FortressWindowSec, a.Nickname, ea, b.Nickname, eb)
	}
	fmt.Fprintln(w)

	drows := [][]string{}
	for _, info := range c.Splits {
		na := a.Deaths[DeathSplit(info.Key)]
		nb := b.Deaths[DeathSplit(info.Key)]
		drows = append(drows, []string{
			info.Label,
			fmt.Sprintf("%d (%s)", na, percent(na, a.DeathTotal)),
			fmt.Sprintf("%d (%s)", nb, percent(nb, b.DeathTotal)),
		})
	}
	drows = append(drows, []string{"Total deaths", fmt.Sprint(a.DeathTotal), fmt.Sprint(b.DeathTotal)})
	fmt.Fprintln(w, "Deaths by split (deliberate spawn-point resets are not counted)")
	RenderTable(w, []string{"Split", a.Nickname, b.Nickname}, drows)
}

func cell(s Summary, stat string) string {
	if s.N == 0 {
		return "no data"
	}
	return fmt.Sprintf("%s (n=%d)", FormatMs(pick(s, stat)), s.N)
}
