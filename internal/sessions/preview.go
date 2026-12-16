package sessions

import (
	"log"
	"os"
	"sort"
	"time"

	"github.com/hackastak/hackatrak/internal/config"
)

// PreviewDay is one session-day credited to one project, with the resolver
// rule that matched. It is what sync --dry-run lists.
type PreviewDay struct {
	Tool   Tool
	Day    string
	Slug   string
	Bucket string
	Rule   string
}

// Preview lists the session-days in [from, to) that Ingest would credit,
// without opening the store or touching any cursor. A transcript last
// modified before from cannot hold activity in the range and is not read.
// A missing configured dir is logged, an unreadable transcript is logged and
// skipped. Several sessions that match the same day, project, tool, and rule
// are one row. Order is day, project, tool, then rule.
func Preview(r *Resolver, cfg config.Sessions, loc *time.Location, from, to time.Time, logger *log.Logger) ([]PreviewDay, error) {
	if loc == nil {
		loc = time.Local
	}
	first, last := from.In(loc).Format(dayLayout), to.In(loc).Format(dayLayout)
	var out []PreviewDay
	seen := map[PreviewDay]bool{}
	for _, src := range sources(cfg) {
		paths, err := transcripts(src, logger)
		if err != nil {
			return nil, err
		}
		for _, path := range paths {
			if info, err := os.Stat(path); err == nil && info.ModTime().Before(from) {
				continue
			}
			parsed, err := readTranscript(path, src.parse, loc)
			if err != nil {
				logf(logger, "sessions: skip %s: %v", path, err)
				continue
			}
			for _, day := range parsed.Days {
				if day.Day < first || day.Day >= last {
					continue
				}
				for _, a := range r.Resolve(day) {
					row := PreviewDay{Tool: day.Tool, Day: day.Day, Slug: a.Slug, Bucket: a.Bucket, Rule: a.Rule}
					if !seen[row] {
						seen[row] = true
						out = append(out, row)
					}
				}
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Day != b.Day {
			return a.Day < b.Day
		}
		if a.Slug != b.Slug {
			return a.Slug < b.Slug
		}
		if a.Tool != b.Tool {
			return a.Tool < b.Tool
		}
		return a.Rule < b.Rule
	})
	return out, nil
}
