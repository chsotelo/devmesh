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
	if c.Command != "open" || c.Port != DefaultPort || !c.Open || c.DM != "/opt/dm" || c.StateDir != "/state/devmesh/ui" {
		t.Errorf("config = %+v", c)
	}
	if c.URL() != "http://127.0.0.1:7373" || c.FriendlyURL() != "http://devmesh.localhost:7373" {
		t.Errorf("url = %s, friendly = %s", c.URL(), c.FriendlyURL())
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

func TestOnlyCommandsThatReachTheMeshNeedTheClient(t *testing.T) {
	for _, cmd := range []string{"link", "stop", "status", "version"} {
		c, err := Parse([]string{cmd}, env(map[string]string{"XDG_STATE_HOME": "/state", "PATH": ""}), io.Discard)
		if err != nil || c.Command != cmd || c.NeedsClient() {
			t.Errorf("%s: config = %+v, err = %v", cmd, c, err)
		}
	}
	for _, cmd := range []string{"open", "serve", "start"} {
		c, err := Parse([]string{cmd}, env(map[string]string{"XDG_STATE_HOME": "/state", "DM_UI_DM": "/opt/dm"}), io.Discard)
		if err != nil || !c.NeedsClient() || c.DM != "/opt/dm" {
			t.Errorf("%s: config = %+v, err = %v", cmd, c, err)
		}
	}
}
