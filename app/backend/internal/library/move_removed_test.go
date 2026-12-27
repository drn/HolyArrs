package library

import (
	"context"
	"os"
	"testing"

	domain "github.com/HolyArrs/holyarrs/app/backend/internal/core/model"
	"github.com/HolyArrs/holyarrs/app/backend/internal/metadata"
)

// A deleted title no longer holds its folder name, so another title can be
// moved there. One that is still in the Library, or comes back, does.
func TestMoveIntoTheFolderOfADeletedTitle(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"movie", "show", "artist"} {
		for _, c := range []struct {
			name, file string
			deleteIt   bool
			keepOnDisk bool
		}{
			{name: "deleted with its files", file: "e1.mkv", deleteIt: true},
			{name: "deleted, files kept, other names", file: "old.mkv", deleteIt: true, keepOnDisk: true},
			{name: "deleted, files kept, same name", file: "e1.mkv", deleteIt: true, keepOnDisk: true},
			{name: "still in the Library", file: "old.mkv"},
		} {
			t.Run(kind+"/"+c.name, func(t *testing.T) {
				w := newMoveWorld(t, kind, duneDir+"/e1.mkv")
				other, err := AddMovie(ctx, w.s, metadata.Movie{Name: "Bluey", Year: 2018, IDs: map[string]string{"tmdb": "77"}},
					AddOptions{LibraryFolderID: movieFolderFor(t, w)}, nil, now, domain.System)
				if err != nil {
					t.Fatal(err)
				}
				w.write("UPDATE titles SET kind = ? WHERE id = ?", kind, other)
				w.write("UPDATE versions SET folder_name = ?, library_folder_id = ? WHERE title_id = ?", duneDir, w.to.ID, other)
				theirs := duneDir + "/" + c.file
				putFile(t, w.s, w.to, other, theirs, "theirs", "adopted")
				// Same size as the file that moves, other bytes.
				writeFile(t, w.at(w.to, theirs), "other:"+theirs)
				w.write("UPDATE files SET size = ? WHERE relative_path = ? AND version_id IN (SELECT id FROM versions WHERE title_id = ?)", len("video:"+theirs), theirs, other)
				before, err := os.ReadFile(w.at(w.to, theirs))
				if err != nil {
					t.Fatal(err)
				}
				if c.deleteIt {
					svc := &Service{Store: w.s, Now: now.UTC}
					if _, err := svc.Remove(ctx, other, RemoveChoice{DeleteFiles: !c.keepOnDisk}, true, domain.System); err != nil {
						t.Fatal(err)
					}
				}
				plans, err := PlanMove(ctx, w.s.Read(), w.s.Read(), w.id, w.to.ID)
				if err != nil || len(plans) != 1 {
					t.Fatalf("%+v %v", plans, err)
				}
				t.Logf("blocked=%q", plans[0].Blocked)
				if !c.deleteIt {
					if plans[0].Blocked != ErrVersionFolder.Error() {
						t.Fatalf("blocked %q", plans[0].Blocked)
					}
					return
				}
				if plans[0].Blocked != "" {
					t.Fatalf("blocked %q", plans[0].Blocked)
				}
				j := w.move(1)
				t.Logf("job %s: %+v", j.State, j.Error)
				if c.keepOnDisk {
					after, err := os.ReadFile(w.at(w.to, theirs))
					if err != nil || string(after) != string(before) {
						t.Fatalf("the deleted title's kept file changed: %q %v", after, err)
					}
					if c.file == "e1.mkv" {
						if _, err := os.Stat(w.at(w.from, duneDir+"/e1.mkv")); err != nil || j.State == "done" {
							t.Fatalf("the file to move must stay: %s %v", j.State, err)
						}
						return
					}
				}
				if _, err := os.Stat(w.at(w.to, duneDir+"/e1.mkv")); err != nil || j.State != "done" {
					t.Fatalf("not moved: %s %v", j.State, err)
				}
			})
		}
	}
}
