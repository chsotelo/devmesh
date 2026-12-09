package config

import (
	"io"
	"strings"
	"testing"
)

func env(m map[string]string) func(string) string { return func(k string) string { return m[k] } }

func TestDefaults(t *testing.T) {
	c, err := Parse(nil, env(map[string]string{"DM_UI_DM": "/opt/dm", "XDG_STATE_HOME": "/state"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if c.Command != "serve" || c.Port != DefaultPort || !c.Open || c.DM != "/opt/dm" || c.StateDir != "/state/devmesh/ui" {
		t.Errorf("config = %+v", c)
	}
	if c.URL() != "http://127.0.0.1:7373" {
		t.Errorf("url = %s", c.URL())
	}
}

func TestOnlyLoopbackAndUnprivilegedPorts(t *testing.T) {
	for _, args := range [][]string{{"--port", "80"}, {"--port", "70000"}, {"--listen", "0.0.0.0"}, {"serve", "extra"}, {"nope"}, {"--demo", "x"}} {
		if _, err := Parse(args, env(map[string]string{"DM_UI_DM": "/opt/dm"}), io.Discard); err == nil {
			t.Errorf("%v was accepted", args)
		}
	}
}

func TestDemoKeepsItsOwnState(t *testing.T) {
	c, err := Parse([]string{"--demo", "phone", "--no-open", "--port", "9000"}, env(map[string]string{"XDG_STATE_HOME": "/state"}), io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(c.StateDir, "/ui/demo") || c.Open || c.Port != 9000 || c.DM != "" {
		t.Errorf("config = %+v", c)
	}
}

func TestLinkNeedsNoClient(t *testing.T) {
	c, err := Parse([]string{"link"}, env(map[string]string{"XDG_STATE_HOME": "/state"}), io.Discard)
	if err != nil || c.Command != "link" {
		t.Errorf("config = %+v, err = %v", c, err)
	}
}
