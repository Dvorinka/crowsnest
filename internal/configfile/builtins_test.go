package configfile

import "testing"

func TestBuiltinDashboardsParseAndValidate(t *testing.T) {
	list, err := BuiltinDashboardList()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 5 {
		t.Fatalf("builtins = %+v", list)
	}
	for _, b := range list {
		if b.ID == "" || b.Name == "" || b.PanelCount == 0 {
			t.Fatalf("builtin = %+v", b)
		}
	}
	all, err := AllBuiltinDashboardsFile()
	if err != nil || len(all.Dashboards) != 5 {
		t.Fatalf("all builtins = %+v (%v)", all, err)
	}
	if _, err := BuiltinFile("missing"); err == nil {
		t.Fatal("missing builtin accepted")
	}
	if _, err := BuiltinFile("../escape"); err == nil {
		t.Fatal("path traversal builtin accepted")
	}
}
