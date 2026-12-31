package fnos

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/mrkinte/cleaner/internal/model"
	"github.com/mrkinte/cleaner/internal/platform"
)

const (
	// AppUsersGroup 是应用用户主组。
	AppUsersGroup = "AppUsers"
	// OfficialAppUsersGroup 是官方应用用户组。
	OfficialAppUsersGroup = "OfficialAppUsers"
)

// AppAccountEvidence 是判定应用用户是否残留的证据。
type AppAccountEvidence struct {
	Username     string
	UID          int
	GID          int
	Home         string
	Shell        string
	Groups       []string
	Groupname    string
	GroupGID     int
	GroupMembers []string
	GroupInUse   bool
	Official     bool
	Protected    bool
	Whitelisted  bool
	RunningPID   int
	HomeEntries  int
	OwnedPaths   []string
	AppName      string
}

// UserDeleteResult 是残留用户清理结果。
type UserDeleteResult struct {
	Removed     int           `json:"removed"`
	Failed      int           `json:"failed"`
	FailedItems []UserFailure `json:"failedItems,omitempty"`
}

// UserFailure 是清理失败的用户及原因。
type UserFailure struct {
	Username string `json:"username"`
	Reason   string `json:"reason"`
}

// Accounts 读取并清理应用系统用户。
type Accounts struct {
	Runner       platform.Runner
	Volumes      []string
	Sources      []InstalledSource
	PasswdPath   string
	GroupPath    string
	ShadowPath   string
	GShadowPath  string
	ProcRoot     string
	AppsRoot     string
	OfficialRoot string
	HomeRoot     string
	UserdelPath  string
	GroupdelPath string
}

type passwdEntry struct {
	Name  string
	UID   int
	GID   int
	Home  string
	Shell string
}

type groupEntry struct {
	Name    string
	GID     int
	Members []string
}

type privilegeConfig struct {
	Username  string `json:"username"`
	Groupname string `json:"groupname"`
}

func parsePasswd(content string) []passwdEntry {
	var entries []passwdEntry
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 7 || fields[0] == "" {
			continue
		}
		uid, uerr := strconv.Atoi(fields[2])
		gid, gerr := strconv.Atoi(fields[3])
		if uerr != nil || gerr != nil {
			continue
		}
		entries = append(entries, passwdEntry{
			Name:  fields[0],
			UID:   uid,
			GID:   gid,
			Home:  fields[5],
			Shell: fields[6],
		})
	}
	return entries
}

func parseGroup(content string) []groupEntry {
	var entries []groupEntry
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Split(line, ":")
		if len(fields) < 4 || fields[0] == "" {
			continue
		}
		gid, err := strconv.Atoi(fields[2])
		if err != nil {
			continue
		}
		entry := groupEntry{Name: fields[0], GID: gid}
		for _, member := range strings.Split(fields[3], ",") {
			member = strings.TrimSpace(member)
			if member != "" {
				entry.Members = append(entry.Members, member)
			}
		}
		entries = append(entries, entry)
	}
	return entries
}

func parseStatusUID(content string) (int, bool) {
	for _, line := range strings.Split(content, "\n") {
		if !strings.HasPrefix(line, "Uid:") {
			continue
		}
		fields := strings.Fields(strings.TrimPrefix(line, "Uid:"))
		if len(fields) == 0 {
			return 0, false
		}
		uid, err := strconv.Atoi(fields[0])
		if err != nil {
			return 0, false
		}
		return uid, true
	}
	return 0, false
}

func isNoLoginShell(shell string) bool {
	switch filepath.Base(shell) {
	case "nologin", "false":
		return true
	}
	return false
}

func containsString(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}

func stringSet(list []string) map[string]struct{} {
	set := make(map[string]struct{}, len(list))
	for _, item := range list {
		set[item] = struct{}{}
	}
	return set
}

func (a Accounts) passwdPath() string {
	if a.PasswdPath != "" {
		return a.PasswdPath
	}
	return "/etc/passwd"
}

func (a Accounts) groupPath() string {
	if a.GroupPath != "" {
		return a.GroupPath
	}
	return "/etc/group"
}

func (a Accounts) shadowPath() string {
	if a.ShadowPath != "" {
		return a.ShadowPath
	}
	return "/etc/shadow"
}

func (a Accounts) gshadowPath() string {
	if a.GShadowPath != "" {
		return a.GShadowPath
	}
	return "/etc/gshadow"
}

func (a Accounts) procRoot() string {
	if a.ProcRoot != "" {
		return a.ProcRoot
	}
	return "/proc"
}

func (a Accounts) appsRoot() string {
	if a.AppsRoot != "" {
		return a.AppsRoot
	}
	return RuntimeRoot
}

func (a Accounts) officialRoot() string {
	if a.OfficialRoot != "" {
		return a.OfficialRoot
	}
	return OfficialRoot
}

func (a Accounts) homeRoot() string {
	if a.HomeRoot != "" {
		return a.HomeRoot
	}
	return "/home"
}

func (a Accounts) userdelBin() string {
	if a.UserdelPath != "" {
		return a.UserdelPath
	}
	if _, err := os.Stat("/usr/sbin/userdel"); err == nil {
		return "/usr/sbin/userdel"
	}
	return "userdel"
}

func (a Accounts) groupdelBin() string {
	if a.GroupdelPath != "" {
		return a.GroupdelPath
	}
	if _, err := os.Stat("/usr/sbin/groupdel"); err == nil {
		return "/usr/sbin/groupdel"
	}
	return "groupdel"
}

func (a Accounts) privilegePaths(app string) []string {
	paths := []string{
		filepath.Join(a.appsRoot(), app, "config", "privilege"),
		filepath.Join(a.officialRoot(), "@appcenter", app, "config", "privilege"),
	}
	for _, vol := range a.Volumes {
		paths = append(paths, filepath.Join(vol, "@appcenter", app, "config", "privilege"))
	}
	return paths
}

// protectedNames 返回已安装应用及其声明的用户名与组名。
func (a Accounts) protectedNames(apps []model.InstalledApp) (map[string]struct{}, map[string]struct{}) {
	users := make(map[string]struct{}, len(apps))
	groups := make(map[string]struct{}, len(apps))
	for _, app := range apps {
		if app.Name == "" {
			continue
		}
		users[app.Name] = struct{}{}
		groups[app.Name] = struct{}{}
		for _, path := range a.privilegePaths(app.Name) {
			raw, err := os.ReadFile(path)
			if err != nil {
				continue
			}
			var cfg privilegeConfig
			if err := json.Unmarshal(raw, &cfg); err != nil {
				continue
			}
			if cfg.Username != "" {
				users[cfg.Username] = struct{}{}
			}
			if cfg.Groupname != "" {
				groups[cfg.Groupname] = struct{}{}
			}
		}
	}
	return users, groups
}

// runningProcesses 返回 uid 对应的首个进程 PID。
func (a Accounts) runningProcesses() map[int]int {
	result := make(map[int]int)
	entries, err := os.ReadDir(a.procRoot())
	if err != nil {
		return result
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || pid <= 0 {
			continue
		}
		raw, err := os.ReadFile(filepath.Join(a.procRoot(), entry.Name(), "status"))
		if err != nil {
			continue
		}
		uid, ok := parseStatusUID(string(raw))
		if !ok {
			continue
		}
		if _, exists := result[uid]; !exists {
			result[uid] = pid
		}
	}
	return result
}

// Collect 收集应用用户及在用证据。
func (a Accounts) Collect(ctx context.Context, apps []model.InstalledApp) ([]AppAccountEvidence, []string) {
	passwdRaw, err := os.ReadFile(a.passwdPath())
	if err != nil {
		return nil, []string{"读取系统用户失败: " + err.Error()}
	}
	groupRaw, err := os.ReadFile(a.groupPath())
	if err != nil {
		return nil, []string{"读取系统用户组失败: " + err.Error()}
	}
	accounts := parsePasswd(string(passwdRaw))
	groups := parseGroup(string(groupRaw))

	groupByName := make(map[string]groupEntry, len(groups))
	for _, group := range groups {
		groupByName[group.Name] = group
	}
	appUsers, ok := groupByName[AppUsersGroup]
	if !ok {
		return nil, []string{"未找到 AppUsers 用户组，跳过残留用户检查"}
	}
	officialGroup, hasOfficial := groupByName[OfficialAppUsersGroup]
	officialMembers := make(map[string]struct{})
	if hasOfficial {
		for _, member := range officialGroup.Members {
			officialMembers[member] = struct{}{}
		}
	}

	protectedUsers, protectedGroups := a.protectedNames(apps)
	running := a.runningProcesses()
	homeRoot := a.homeRoot()

	evidences := []AppAccountEvidence{}
	for _, acc := range accounts {
		if ctx.Err() != nil {
			break
		}
		isOfficial := false
		if _, ok := officialMembers[acc.Name]; ok {
			isOfficial = true
		}
		if hasOfficial && acc.GID == officialGroup.GID {
			isOfficial = true
		}
		if acc.GID != appUsers.GID && !isOfficial {
			continue
		}
		if !isNoLoginShell(acc.Shell) {
			continue
		}
		if acc.Home != filepath.Join(homeRoot, acc.Name) {
			continue
		}

		ev := AppAccountEvidence{
			Username: acc.Name,
			UID:      acc.UID,
			GID:      acc.GID,
			Home:     acc.Home,
			Shell:    acc.Shell,
			Official: isOfficial,
			Groups:   []string{},
		}
		if pid, alive := running[acc.UID]; alive {
			ev.RunningPID = pid
		}
		for _, group := range groups {
			if group.Name == acc.Name || group.GID == acc.GID {
				continue
			}
			if containsString(group.Members, acc.Name) {
				ev.Groups = append(ev.Groups, group.Name)
			}
		}
		sort.Strings(ev.Groups)

		if group, ok := groupByName[acc.Name]; ok {
			ev.Groupname = group.Name
			ev.GroupGID = group.GID
			for _, member := range group.Members {
				if member != acc.Name {
					ev.GroupMembers = append(ev.GroupMembers, member)
				}
			}
			sort.Strings(ev.GroupMembers)
			for _, other := range accounts {
				if other.Name != acc.Name && other.GID == group.GID {
					ev.GroupInUse = true
					break
				}
			}
		}

		_, protectedUser := protectedUsers[acc.Name]
		_, protectedGroup := protectedGroups[acc.Name]
		ev.Protected = protectedUser || protectedGroup

		if entries, rerr := os.ReadDir(acc.Home); rerr == nil {
			ev.HomeEntries = len(entries)
		} else if !os.IsNotExist(rerr) {
			ev.HomeEntries = 1
		}
		evidences = append(evidences, ev)
	}
	sort.Slice(evidences, func(i, j int) bool { return evidences[i].Username < evidences[j].Username })
	return evidences, nil
}

// loadInstalled 读取已安装应用清单。
func (a Accounts) loadInstalled(ctx context.Context) ([]model.InstalledApp, error) {
	sources := a.Sources
	if len(sources) == 0 {
		sources = []InstalledSource{
			PostgresSource{Runner: a.Runner},
			CLISource{Runner: a.Runner},
		}
	}
	var errs []string
	for _, src := range sources {
		apps, err := src.List(ctx)
		if err == nil {
			return apps, nil
		}
		errs = append(errs, src.Name()+": "+err.Error())
	}
	return nil, errors.New(strings.Join(errs, "; "))
}

// Delete 删除应用用户及同名组。
func (a Accounts) Delete(ctx context.Context, usernames []string, whitelist []string) (UserDeleteResult, error) {
	result := UserDeleteResult{}
	if len(usernames) == 0 {
		return result, nil
	}
	passwdRaw, err := os.ReadFile(a.passwdPath())
	if err != nil {
		return result, fmt.Errorf("读取系统用户失败: %w", err)
	}
	groupRaw, err := os.ReadFile(a.groupPath())
	if err != nil {
		return result, fmt.Errorf("读取系统用户组失败: %w", err)
	}
	apps, err := a.loadInstalled(ctx)
	if err != nil {
		return result, fmt.Errorf("无法获取已安装应用清单: %w", err)
	}

	accounts := parsePasswd(string(passwdRaw))
	groups := parseGroup(string(groupRaw))
	accountByName := make(map[string]passwdEntry, len(accounts))
	for _, acc := range accounts {
		accountByName[acc.Name] = acc
	}
	groupByName := make(map[string]groupEntry, len(groups))
	for _, group := range groups {
		groupByName[group.Name] = group
	}
	appUsers, ok := groupByName[AppUsersGroup]
	if !ok {
		return result, errors.New("未找到 AppUsers 用户组")
	}
	officialGroup, hasOfficial := groupByName[OfficialAppUsersGroup]
	officialMembers := make(map[string]struct{})
	if hasOfficial {
		for _, member := range officialGroup.Members {
			officialMembers[member] = struct{}{}
		}
	}
	protectedUsers, protectedGroups := a.protectedNames(apps)
	whitelisted := stringSet(whitelist)
	running := a.runningProcesses()
	homeRoot := a.homeRoot()

	type candidate struct {
		name  string
		group string
	}
	var candidates []candidate
	fail := func(name, reason string) {
		result.FailedItems = append(result.FailedItems, UserFailure{Username: name, Reason: reason})
	}

	for _, name := range usernames {
		acc, ok := accountByName[name]
		if !ok {
			fail(name, "用户不存在")
			continue
		}
		_, officialMember := officialMembers[name]
		isOfficial := officialMember || (hasOfficial && acc.GID == officialGroup.GID)
		if isOfficial {
			fail(name, "官方应用用户，暂不处理")
			continue
		}
		if acc.GID != appUsers.GID {
			fail(name, "不是应用用户")
			continue
		}
		if !isNoLoginShell(acc.Shell) || acc.Home != filepath.Join(homeRoot, name) {
			fail(name, "用户信息不符合应用用户特征")
			continue
		}
		if _, ok := protectedUsers[name]; ok {
			fail(name, "已安装应用仍在使用该用户")
			continue
		}
		if _, ok := protectedGroups[name]; ok {
			fail(name, "已安装应用仍在使用该用户")
			continue
		}
		if _, ok := whitelisted[name]; ok {
			fail(name, "命中白名单")
			continue
		}
		if pid, alive := running[acc.UID]; alive {
			fail(name, "进程仍在运行 (PID "+strconv.Itoa(pid)+")")
			continue
		}

		groupName := ""
		if group, ok := groupByName[name]; ok && group.GID != acc.GID {
			blocked := false
			for _, member := range group.Members {
				if member != name {
					fail(name, "同名组仍包含其他成员: "+member)
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			for _, other := range accounts {
				if other.Name != name && other.GID == group.GID {
					fail(name, "同名组仍被其他用户使用")
					blocked = true
					break
				}
			}
			if blocked {
				continue
			}
			groupName = group.Name
		}
		candidates = append(candidates, candidate{name: name, group: groupName})
	}

	if len(candidates) == 0 {
		result.Failed = len(result.FailedItems)
		return result, nil
	}

	for _, item := range candidates {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if _, err := a.Runner.Run(ctx, a.userdelBin(), item.name); err != nil {
			fail(item.name, "userdel 失败: "+err.Error())
			continue
		}
		if a.accountExists(item.name) {
			fail(item.name, "userdel 执行后用户仍存在")
			continue
		}
		result.Removed++
		if item.group == "" {
			continue
		}
		if _, err := a.Runner.Run(ctx, a.groupdelBin(), item.group); err != nil {
			fail(item.name, "用户已删除，但同名组 "+item.group+" 删除失败: "+err.Error())
		}
	}
	result.Failed = len(result.FailedItems)
	return result, nil
}

func (a Accounts) accountExists(name string) bool {
	raw, err := os.ReadFile(a.passwdPath())
	if err != nil {
		return true
	}
	for _, acc := range parsePasswd(string(raw)) {
		if acc.Name == name {
			return true
		}
	}
	return false
}
