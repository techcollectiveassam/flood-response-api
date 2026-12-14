package demo

import "testing"

func TestDemoIDIsStable(t *testing.T) {
	const wantDisasterRefID = "fccc7a44-d21a-58e6-9b99-420933795234"

	if got := DemoID("assam-2022", "disaster", "root").String(); got != wantDisasterRefID {
		t.Errorf("DemoID() = %s, want %s; changing this would orphan seeded rows", got, wantDisasterRefID)
	}

	first := DemoID("assam-2022", "affected_area", "barpeta")
	second := DemoID("assam-2022", "affected_area", "barpeta")
	if first != second {
		t.Errorf("DemoID() is not stable: %s != %s", first, second)
	}
	if first.Version() != 5 {
		t.Errorf("DemoID() version = %d, want 5", first.Version())
	}
}

func TestDemoIDDependsOnAllInputs(t *testing.T) {
	base := DemoID("assam-2022", "affected_area", "barpeta")
	variants := []struct {
		name string
		id   string
	}{
		{"dataset", DemoID("assam-2023", "affected_area", "barpeta").String()},
		{"entity type", DemoID("assam-2022", "relief_request", "barpeta").String()},
		{"entity key", DemoID("assam-2022", "affected_area", "dhubri").String()},
	}
	for _, variant := range variants {
		if variant.id == base.String() {
			t.Errorf("%s did not change the UUID", variant.name)
		}
	}
}
