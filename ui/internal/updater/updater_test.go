package updater

import (
	"context"
	"io"
	"log"
	"testing"
	"time"

	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

type fake struct {
	info    mesh.Update
	started int
}

func (f *fake) UpdateInfo(context.Context) (mesh.Update, error) { return f.info, nil }
func (f *fake) StartUpdate(context.Context) error               { f.started++; return nil }

func newUpdater(t *testing.T, f *fake, now *time.Time) *Updater {
	t.Helper()
	return &Updater{Backend: f, StateDir: t.TempDir(), Log: log.New(io.Discard, "", 0), Now: func() time.Time { return *now }}
}

func TestInstallsOnlyWhatItMay(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	for _, c := range []struct {
		name string
		info mesh.Update
		want int
	}{
		{"newer and automatic", mesh.Update{Current: "1.0.0", Available: "1.1.0", Newer: true, Mode: mesh.UpdateAuto}, 1},
		{"nothing newer", mesh.Update{Current: "1.1.0", Available: "1.1.0", Mode: mesh.UpdateAuto}, 0},
		{"keys not signed", mesh.Update{Current: "1.0.0", Available: "1.1.0", Newer: true, Mode: mesh.UpdateManual}, 0},
		{"the system updates", mesh.Update{Current: "1.0.0", Available: "1.1.0", Newer: true, Mode: mesh.UpdateSystem}, 0},
	} {
		f := &fake{info: c.info}
		newUpdater(t, f, &now).Check(context.Background())
		if f.started != c.want {
			t.Errorf("%s: started %d times, want %d", c.name, f.started, c.want)
		}
	}
}

func TestAFailedInstallIsNotRetriedInALoop(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	f := &fake{info: mesh.Update{Current: "1.0.0", Available: "1.1.0", Newer: true, Mode: mesh.UpdateAuto}}
	u := newUpdater(t, f, &now)
	u.Check(context.Background())
	now = now.Add(time.Hour)
	u.Check(context.Background())
	if f.started != 1 {
		t.Fatalf("started %d times within the hour", f.started)
	}
	if last, ok := Last(u.StateDir); !ok || last.From != "1.0.0" || last.To != "1.1.0" {
		t.Fatalf("record: %+v %v", last, ok)
	}
	now = now.Add(retryAfter)
	u.Check(context.Background())
	if f.started != 2 {
		t.Fatalf("not retried after %s", retryAfter)
	}
	f.info.Available = "1.2.0"
	u.Check(context.Background())
	if f.started != 3 {
		t.Fatal("a newer version was held back by the older attempt")
	}
}
