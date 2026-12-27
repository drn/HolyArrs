package sources

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"testing"

	"github.com/HolyArrs/holyarrs/app/backend/internal/core/database"
	"github.com/HolyArrs/holyarrs/app/backend/internal/core/jobs"
	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/mediafiles"
)

// addAlbums stores one artist with an album of each given track count, every track wanted.
func addAlbums(t *testing.T, f fixture, tracks ...int) (slots [][]int64) {
	t.Helper()
	err := f.s.Write(context.Background(), func(tx *sql.Tx) error {
		var pr, lf int64
		if err := tx.QueryRow("SELECT id FROM pick_rules WHERE name = ?", mediafiles.LosslessFirstName).Scan(&pr); err != nil {
			return err
		}
		if err := tx.QueryRow("SELECT id FROM library_folders LIMIT 1").Scan(&lf); err != nil {
			return err
		}
		ti := &mediafiles.Title{Kind: "artist", GateDriver: "none", Name: "Glass Harbour", SortName: "glass harbour",
			Aliases: []string{}, SourceIDs: map[string]string{}, MetadataSource: "musicbrainz", KeepUpToDate: true, NewPartsPolicy: "all",
			ReleaseGate: "released", MusicTypes: []string{"album"}, WhyAdded: "by_hand", Artwork: []string{}, Status: "running", State: "active"}
		if _, err := database.Insert(tx, "titles", ti, domain.System); err != nil {
			return err
		}
		v := &mediafiles.Version{TitleID: ti.ID, Label: "Main", PickRulesID: pr, LibraryFolderID: lf, FolderName: "Glass Harbour", KeepUpToDate: true, IsMain: true}
		if _, err := database.Insert(tx, "versions", v, domain.System); err != nil {
			return err
		}
		for a, n := range tracks {
			p := &mediafiles.Part{TitleID: ti.ID, Kind: "album", Name: fmt.Sprintf("Album %d", a+1), ReleaseType: ptr("album"), KeepUpToDate: true,
				Included: true, SourceIDs: map[string]string{}, Pressings: []mediafiles.Pressing{}, SecondaryTypes: []string{}}
			if _, err := database.Insert(tx, "parts", p, domain.System); err != nil {
				return err
			}
			ids := []int64{}
			for k := 1; k <= n; k++ {
				it := &mediafiles.Item{TitleID: ti.ID, PartID: &p.ID, Kind: "track", Numbers: mediafiles.Numbers{Disc: ptr(1), Track: ptr(k)},
					Name: ptr("Track"), KeepUpToDate: true, SourceIDs: map[string]string{}}
				if _, err := database.Insert(tx, "items", it, domain.System); err != nil {
					return err
				}
				sl := &mediafiles.Slot{ItemID: it.ID, VersionID: v.ID, State: mediafiles.SlotWanted}
				if _, err := database.Insert(tx, "slots", sl, domain.System); err != nil {
					return err
				}
				ids = append(ids, sl.ID)
			}
			slots = append(slots, ids)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return slots
}

// searchedOn dates the last search of the Slots' items.
func searchedOn(t *testing.T, f fixture, day string, slots ...int64) {
	t.Helper()
	for _, id := range slots {
		exec(t, f, "UPDATE items SET last_searched_at = ? WHERE id = (SELECT item_id FROM slots WHERE id = ?)", day, id)
	}
}

func TestHandleSearchMissing_LimitCountsSearches(t *testing.T) {
	ts := &tvServer{answer: func(url.Values) []string { return nil }}
	f := seedShow(t, ts.start(t), nil) // a movie, season 1 with 3 episodes and one episode of season 2
	albums := addAlbums(t, f.fixture, 4, 3)
	searchedOn(t, f.fixture, "2020-01-01T00:00:00Z", albums[0]...)
	searchedOn(t, f.fixture, "2020-01-02T00:00:00Z", albums[1]...)
	sr := &Searcher{Store: f.s}
	run := func(limit string, params map[string]any, slots, queued, seasons, albums float64) {
		t.Helper()
		exec(t, f.fixture, "DELETE FROM jobs")
		setSetting(t, f.fixture, SettingMissingCount, limit)
		j := runKind(t, f.fixture, sr, jobs.KindSearchMissing, nil, params)
		r := j.Result
		if j.State != "done" || r["slots"] != slots || r["queued"] != queued || r["seasons"] != seasons || r["albums"] != albums {
			t.Fatalf("limit %s: %s %+v", limit, j.State, r)
		}
	}
	// The movie, season 1 and the single episode are never searched, so they go first.
	run("3", nil, 5, 3, 1, 0)
	// With two more places, both albums follow, each counted once.
	run("5", nil, 12, 5, 1, 2)
	// Searched items go to the back, so the albums get their turn.
	searchedOn(t, f.fixture, "2021-01-01T00:00:00Z", f.slotID, f.slots["S01E01"], f.slots["S01E02"], f.slots["S01E03"], f.slots["S02E01"])
	run("2", nil, 7, 2, 0, 2)
	run("1", nil, 4, 1, 0, 1)
	// A limit of 0 queues nothing.
	run("0", nil, 0, 0, 0, 0)
	// A search started by hand is held to the bulk cap, counted the same way.
	exec(t, f.fixture, `INSERT INTO settings (grp, key, value, created_at, created_by, updated_at, updated_by)
		VALUES ('what_to_pick', 'bulk_search_cap', '2', '2026-01-01T00:00:00Z', '{}', '2026-01-01T00:00:00Z', '{}')`)
	run("0", map[string]any{"which": "missing"}, 7, 2, 0, 2)
	// Episodes of a show that takes a few at a time each count.
	sr.PackReady = func(context.Context, []string) bool { return true }
	exec(t, f.fixture, "UPDATE titles SET pack_window = 2 WHERE id = ?", f.titleID)
	searchedOn(t, f.fixture, "2019-01-01T00:00:00Z", f.slots["S01E01"], f.slots["S01E02"])
	run("2", nil, 2, 2, 0, 0)
}
