package mesh

import "testing"

func TestValidName(t *testing.T) {
	for _, s := range []string{"a", "laptop", "pc-2", "a234567890123456"} {
		if !ValidName(s) {
			t.Errorf("ValidName(%q) = false", s)
		}
	}
	for _, s := range []string{"", "Laptop", "2pc", "-x", "a2345678901234567", "a b", "a;id", "a\n", "../x", "a_b"} {
		if ValidName(s) {
			t.Errorf("ValidName(%q) = true", s)
		}
	}
}

func TestValidNewName(t *testing.T) {
	for _, s := range []string{"hub", "hub-admin", "lap-b", "Desk"} {
		if ValidNewName(s) {
			t.Errorf("ValidNewName(%q) = true", s)
		}
	}
	if !ValidNewName("desk-2") {
		t.Error("ValidNewName(desk-2) = false")
	}
}

func TestValidDuration(t *testing.T) {
	for _, s := range []string{"1m", "30m", "2h", "4h", "240m"} {
		if !ValidDuration(s) {
			t.Errorf("ValidDuration(%q) = false", s)
		}
	}
	for _, s := range []string{"", "0m", "5h", "241m", "30", "30s", "-1m", "1m;", " 1m"} {
		if ValidDuration(s) {
			t.Errorf("ValidDuration(%q) = true", s)
		}
	}
}

func TestValidCode(t *testing.T) {
	if !ValidCode("Ab0+/Ab0+/Ab0+/x") {
		t.Error("a 16 character base64 tail was refused")
	}
	for _, s := range []string{"", "short", "Ab0+/Ab0+/Ab0+/xy", "Ab0+/Ab0+/Ab0+/\n", "Ab0+/Ab0 /Ab0+/x"} {
		if ValidCode(s) {
			t.Errorf("ValidCode(%q) = true", s)
		}
	}
}

func TestStatusOnline(t *testing.T) {
	if (Status{Path: PathOffline}).Online() || (Status{Path: PathNone}).Online() {
		t.Error("offline counted as online")
	}
	if !(Status{Path: PathTunnel}).Online() {
		t.Error("tunnel not counted as online")
	}
}
