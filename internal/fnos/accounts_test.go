package fnos

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

type stubInstalledSource struct {
	apps []model.InstalledApp
	err  error
}

func (s stubInstalledSource) Name() string { return "stub" }

func (s stubInstalledSource) List(context.Context) ([]model.InstalledApp, error) {
	return s.apps, s.err
}

func writeAccountFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("创建目录失败: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("写入 %s 失败: %v", path, err)
	}
}

func TestParsePasswdAndGroup(t *testing.T) {
	passwd := parsePasswd("root:x:0:0:root:/root:/bin/bash\n" +
		"broken:x:abc:901::/home/broken:/usr/sbin/nologin\n" +
		"aurora-desk:x:979:901::/home/aurora-desk:/usr/sbin/nologin\n" +
		"\n")
	if len(passwd) != 2 {
		t.Fatalf("passwd 条目数 = %d, want 2: %+v", len(passwd), passwd)
	}
	if passwd[1].Name != "aurora-desk" || passwd[1].UID != 979 || passwd[1].GID != 901 ||
		passwd[1].Home != "/home/aurora-desk" || passwd[1].Shell != "/usr/sbin/nologin" {
		t.Fatalf("解析结果错误: %+v", passwd[1])
	}

	groups := parseGroup("AppUsers:x:901:\n" +
		"docker:x:994:atlas-fnos,cleaner-store\n" +
		"bad:x:oops:\n")
	if len(groups) != 2 {
		t.Fatalf("group 条目数 = %d, want 2: %+v", len(groups), groups)
	}
	if len(groups[1].Members) != 2 || groups[1].Members[0] != "atlas-fnos" {
		t.Fatalf("组成员解析错误: %+v", groups[1])
	}
}

func TestCollectAppAccounts(t *testing.T) {
	root := t.TempDir()
	passwdPath := filepath.Join(root, "passwd")
	groupPath := filepath.Join(root, "group")
	homeRoot := filepath.Join(root, "home")
	procRoot := filepath.Join(root, "proc")
	appsRoot := filepath.Join(root, "apps")

	writeAccountFile(t, passwdPath, strings.Join([]string{
		"root:x:0:0:root:/root:/bin/bash",
		"marjin:x:1000:1001::" + filepath.Join(homeRoot, "marjin") + ":/bin/bash",
		"cleaner:x:988:901::" + filepath.Join(homeRoot, "cleaner") + ":/usr/sbin/nologin",
		"aurora-desk:x:979:901::" + filepath.Join(homeRoot, "aurora-desk") + ":/usr/sbin/nologin",
		"atlas-fnos:x:993:901::" + filepath.Join(homeRoot, "atlas-fnos") + ":/usr/sbin/nologin",
		"trim.photos:x:991:901::" + filepath.Join(homeRoot, "trim.photos") + ":/usr/sbin/nologin",
		"realuser:x:1001:1001::" + filepath.Join(homeRoot, "realuser") + ":/bin/bash",
	}, "\n")+"\n")
	writeAccountFile(t, groupPath, strings.Join([]string{
		"AppUsers:x:901:",
		"OfficialAppUsers:x:902:trim.photos",
		"docker:x:994:atlas-fnos",
		"cleaner:x:983:cleaner",
		"aurora-desk:x:974:aurora-desk",
		"atlas-fnos:x:988:atlas-fnos",
		"trim.photos:x:986:trim.photos",
	}, "\n")+"\n")
	writeAccountFile(t, filepath.Join(appsRoot, "cleaner", "config", "privilege"),
		`{"defaults":{"run-as":"root"},"username":"cleaner","groupname":"cleaner"}`)
	writeAccountFile(t, filepath.Join(appsRoot, "com.aurora.notes", "config", "privilege"),
		`{"defaults":{"run-as":"package"},"username":"aurora-desk","groupname":"aurora-desk"}`)
	writeAccountFile(t, filepath.Join(homeRoot, "atlas-fnos", "notes.txt"), "x")
	writeAccountFile(t, filepath.Join(procRoot, "123", "status"), "Name:\tatlas\nUid:\t993\t993\t993\t993\n")

	accounts := Accounts{
		PasswdPath: passwdPath,
		GroupPath:  groupPath,
		ProcRoot:   procRoot,
		AppsRoot:   appsRoot,
		HomeRoot:   homeRoot,
	}
	apps := []model.InstalledApp{
		{Name: "cleaner"},
		{Name: "com.aurora.notes"},
	}
	evidences, warnings := accounts.Collect(context.Background(), apps)
	if len(warnings) != 0 {
		t.Fatalf("不应有告警: %v", warnings)
	}
	if len(evidences) != 4 {
		t.Fatalf("用户数 = %d, want 4: %+v", len(evidences), evidences)
	}

	byName := make(map[string]AppAccountEvidence, len(evidences))
	for _, ev := range evidences {
		byName[ev.Username] = ev
	}

	if ev := byName["cleaner"]; !ev.Protected {
		t.Fatalf("cleaner 应受已安装应用保护: %+v", ev)
	}
	if ev := byName["aurora-desk"]; !ev.Protected {
		t.Fatalf("aurora-desk 应受已安装应用声明的用户名保护: %+v", ev)
	}
	atlas := byName["atlas-fnos"]
	if atlas.Protected || atlas.Official {
		t.Fatalf("atlas-fnos 不应被保护或视为官方用户: %+v", atlas)
	}
	if atlas.RunningPID != 123 {
		t.Fatalf("atlas-fnos 运行进程 = %d, want 123", atlas.RunningPID)
	}
	if atlas.HomeEntries != 1 {
		t.Fatalf("atlas-fnos 主目录条目数 = %d, want 1", atlas.HomeEntries)
	}
	if atlas.Groupname != "atlas-fnos" || len(atlas.Groups) != 1 || atlas.Groups[0] != "docker" {
		t.Fatalf("atlas-fnos 组信息错误: %+v", atlas)
	}
	if ev := byName["trim.photos"]; !ev.Official {
		t.Fatalf("trim.photos 应标记为官方用户: %+v", ev)
	}
}

func writeDeleteScript(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o755); err != nil {
		t.Fatalf("写入脚本失败: %v", err)
	}
}

func TestDeleteAppUsers(t *testing.T) {
	root := t.TempDir()
	passwdPath := filepath.Join(root, "passwd")
	groupPath := filepath.Join(root, "group")
	shadowPath := filepath.Join(root, "shadow")
	gshadowPath := filepath.Join(root, "gshadow")
	userdel := filepath.Join(root, "userdel")
	groupdel := filepath.Join(root, "groupdel")

	writeAccountFile(t, passwdPath, strings.Join([]string{
		"marjin:x:1000:1001::/home/marjin:/bin/bash",
		"cleaner:x:988:901::/home/cleaner:/usr/sbin/nologin",
		"aurora-desk:x:979:901::/home/aurora-desk:/usr/sbin/nologin",
		"DDNS-GO:x:992:901::/home/DDNS-GO:/usr/sbin/nologin",
		"trim.photos:x:991:901::/home/trim.photos:/usr/sbin/nologin",
	}, "\n")+"\n")
	writeAccountFile(t, groupPath, strings.Join([]string{
		"AppUsers:x:901:",
		"OfficialAppUsers:x:902:trim.photos",
		"cleaner:x:983:cleaner",
		"aurora-desk:x:974:aurora-desk",
		"DDNS-GO:x:987:DDNS-GO",
		"trim.photos:x:986:trim.photos",
	}, "\n")+"\n")
	writeAccountFile(t, shadowPath, "root:*:1::::::\n")
	writeAccountFile(t, gshadowPath, "root:*::\n")

	writeDeleteScript(t, userdel, `sed -i "/^$1:/d" "`+passwdPath+`"`)
	writeDeleteScript(t, groupdel, `sed -i "/^$1:/d" "`+groupPath+`"`)

	accounts := Accounts{
		Runner:       platform.Runner{},
		PasswdPath:   passwdPath,
		GroupPath:    groupPath,
		ShadowPath:   shadowPath,
		GShadowPath:  gshadowPath,
		AppsRoot:     filepath.Join(root, "apps"),
		ProcRoot:     filepath.Join(root, "proc"),
		UserdelPath:  userdel,
		GroupdelPath: groupdel,
		Sources: []InstalledSource{
			stubInstalledSource{apps: []model.InstalledApp{{Name: "cleaner"}}},
		},
	}

	result, err := accounts.Delete(context.Background(),
		[]string{"aurora-desk", "DDNS-GO", "cleaner", "marjin", "trim.photos", "ghost"},
		[]string{"DDNS-GO"})
	if err != nil {
		t.Fatalf("Delete 失败: %v", err)
	}
	if result.Removed != 1 {
		t.Fatalf("Removed = %d, want 1, failed = %+v", result.Removed, result.FailedItems)
	}
	if result.Failed != 5 || len(result.FailedItems) != 5 {
		t.Fatalf("Failed = %d, items = %+v", result.Failed, result.FailedItems)
	}

	reasons := make(map[string]string, len(result.FailedItems))
	for _, item := range result.FailedItems {
		reasons[item.Username] = item.Reason
	}
	if !strings.Contains(reasons["cleaner"], "已安装应用") {
		t.Fatalf("cleaner 失败原因 = %q", reasons["cleaner"])
	}
	if !strings.Contains(reasons["DDNS-GO"], "白名单") {
		t.Fatalf("DDNS-GO 失败原因 = %q", reasons["DDNS-GO"])
	}
	if !strings.Contains(reasons["marjin"], "不是应用用户") {
		t.Fatalf("marjin 失败原因 = %q", reasons["marjin"])
	}
	if !strings.Contains(reasons["trim.photos"], "官方应用用户") {
		t.Fatalf("trim.photos 失败原因 = %q", reasons["trim.photos"])
	}
	if !strings.Contains(reasons["ghost"], "用户不存在") {
		t.Fatalf("ghost 失败原因 = %q", reasons["ghost"])
	}

	passwdAfter, err := os.ReadFile(passwdPath)
	if err != nil {
		t.Fatalf("读取 passwd 失败: %v", err)
	}
	if strings.Contains(string(passwdAfter), "aurora-desk:") {
		t.Fatalf("aurora-desk 未被删除: %s", passwdAfter)
	}
	groupAfter, err := os.ReadFile(groupPath)
	if err != nil {
		t.Fatalf("读取 group 失败: %v", err)
	}
	if strings.Contains(string(groupAfter), "aurora-desk:") {
		t.Fatalf("aurora-desk 组未被删除: %s", groupAfter)
	}
}
