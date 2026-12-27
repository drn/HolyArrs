package sources

import (
	"context"
	"database/sql"
	"strings"
)

// missingSlot is a Slot a missing search will queue a search for.
type missingSlot struct {
	id, part, ver int64
	kind          string
}

// seasonKey is one season or album in one Version.
type seasonKey struct{ part, ver int64 }

// searchedTogether says which season or album search covers s, and false when
// s is counted and searched by itself: a movie, or one of the next few
// episodes of a show that takes a few at a time.
func (s missingSlot) searchedTogether(few map[int64]bool) (seasonKey, bool) {
	return seasonKey{s.part, s.ver}, s.part > 0 && (s.kind == "artist" || s.kind == "show" && !few[s.ver])
}

// missingSlots lists the Slots to search, least recently searched first,
// leaving out the Titles in skipTitles (given as id text) because their own
// search covers them, and the Slots in held, which their own search would
// skip. limit counts searches, not Slots (a negative limit lists all): a season
// or album in one Version counts once, and all its Slots are listed.
func missingSlots(ctx context.Context, db *sql.DB, f missingFilter, shows, music bool, skipTitles []string, held []int64, few map[int64]bool, limit int) ([]missingSlot, error) {
	q := `SELECT s.id, t.kind, COALESCE(i.part_id, 0), s.version_id` + f.from()
	if len(skipTitles) > 0 {

		// Their own search covers them, so the cap goes to the rest.
		q += ` AND t.id NOT IN (` + strings.Join(skipTitles, ", ") + `)`
	}
	q += notHeld(held)
	q += ` ORDER BY i.last_searched_at IS NOT NULL, i.last_searched_at, s.id`
	rows, err := db.QueryContext(ctx, q, f.args(shows, music)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []missingSlot
	counted := map[seasonKey]bool{}
	searches := 0
	for rows.Next() {
		var s missingSlot
		if err := rows.Scan(&s.id, &s.kind, &s.part, &s.ver); err != nil {
			return nil, err
		}
		key, together := s.searchedTogether(few)
		if !together || !counted[key] {
			if limit >= 0 && searches >= limit {
				continue
			}
			searches++
			if together {
				counted[key] = true
			}
		}
		out = append(out, s)
	}
	return out, rows.Err()
}
