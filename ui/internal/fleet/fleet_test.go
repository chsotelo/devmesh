package fleet

import (
	"context"
	"testing"

	"github.com/chsotelo/devmesh/ui/internal/demo"
	"github.com/chsotelo/devmesh/ui/internal/mesh"
)

func TestViewAnswersAtOnceAndFillsInLater(t *testing.T) {
	s := New(demo.New(mesh.KindMachine).Instant())
	v := s.View(context.Background())
	if len(v.Members) != 6 || len(v.Machines()) != 4 || len(v.Phones()) != 2 {
		t.Fatalf("members = %d (machines %d, phones %d)", len(v.Members), len(v.Machines()), len(v.Phones()))
	}
	if v.Self.Name != "notebook" {
		t.Errorf("self = %q", v.Self.Name)
	}
	s.Wait()
	v = s.View(context.Background())
	if !v.HubKnown || !v.Hub.Reachable {
		t.Errorf("hub = %+v known=%v", v.Hub, v.HubKnown)
	}
	me, _ := v.Member("notebook")
	if !me.IsSelf || !me.Known || me.Status.Path != mesh.PathSelf {
		t.Errorf("self member = %+v", me)
	}
	mini, _ := v.Member("mini")
	if !mini.Known || mini.Status.Online() || !mini.Status.CanWake {
		t.Errorf("mini = %+v", mini)
	}
}

func TestForgetAsksAgain(t *testing.T) {
	b := demo.New(mesh.KindMachine).Instant()
	s := New(b)
	s.View(context.Background())
	s.Wait()
	if err := b.Power(context.Background(), "mini", mesh.PowerWake); err != nil {
		t.Fatal(err)
	}
	s.Forget("mini")
	s.View(context.Background())
	s.Wait()
	mini, _ := s.View(context.Background()).Member("mini")
	if !mini.Status.Online() {
		t.Errorf("mini is still offline after the wake-up: %+v", mini.Status)
	}
}

func TestRemovedDevicesLeaveTheView(t *testing.T) {
	b := demo.New(mesh.KindMachine).Instant()
	s := New(b)
	s.View(context.Background())
	s.Wait()
	if err := b.Remove(context.Background(), "tablet", nil); err != nil {
		t.Fatal(err)
	}
	s.Reload(context.Background())
	if _, ok := s.View(context.Background()).Member("tablet"); ok {
		t.Error("tablet is still listed")
	}
	s.Wait()
}
