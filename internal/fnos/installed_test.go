package fnos

import "testing"

func TestParseAppRows(t *testing.T) {
	out := "atlas-fnos\tAtlas\t1.5.0\trunning\r\n" +
		"photo-app\t\t\t\n" +
		"\n" +
		"lonely\n"
	apps := parseAppRows(out)

	if len(apps) != 3 {
		t.Fatalf("应用数 = %d, want 3, apps = %+v", len(apps), apps)
	}
	first := apps[0]
	if first.Name != "atlas-fnos" || first.Display != "Atlas" || first.Version != "1.5.0" || first.Status != "running" {
		t.Fatalf("首行解析错误: %+v", first)
	}
	if first.Source != "postgres" {
		t.Fatalf("来源 = %q", first.Source)
	}
	if second := apps[1]; second.Name != "photo-app" || second.Display != "" {
		t.Fatalf("空字段解析错误: %+v", second)
	}
	if third := apps[2]; third.Name != "lonely" {
		t.Fatalf("无分隔行解析错误: %+v", third)
	}
}

func TestParseCLITable(t *testing.T) {
	out := "┌──────────┬────────┬─────────┬─────────┬──────┐\n" +
		"│ APP NAME │ DISPLAY│ VERSION │ STATUS  │ SIZE │\n" +
		"│──────────┼────────┼─────────┼─────────┼──────│\n" +
		"│ atlas    │ Atlas  │ 1.5.0   │ running │ 1GB  │\n" +
		"not a table row\n" +
		"│ photo    │        │         │ stopped │      │\n"

	apps := parseCLITable(out)
	if len(apps) != 2 {
		t.Fatalf("应用数 = %d, want 2, apps = %+v", len(apps), apps)
	}
	if first := apps[0]; first.Name != "atlas" || first.Display != "Atlas" || first.Version != "1.5.0" || first.Status != "running" {
		t.Fatalf("首行解析错误: %+v", first)
	}
	if apps[0].Source != "appcenter-cli" {
		t.Fatalf("来源 = %q", apps[0].Source)
	}
	if second := apps[1]; second.Name != "photo" || second.Status != "stopped" {
		t.Fatalf("空字段行解析错误: %+v", second)
	}
}
