package diskdb

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/mrkinte/cleaner/internal/model"
)

// FileCategoryOther 是未匹配任何分类时的兜底分类标识，不可编辑。
const FileCategoryOther = "other"

const (
	maxCategoryCount = 50
	maxCategoryExts  = 300
	maxExtLength     = 32
)

var categoryPalette = []string{
	"#0aa3b5", "#da1d23", "#ebb40f", "#187a2f", "#ad213e", "#e65832",
	"#a87b64", "#da0d68", "#7c4dff", "#00897b", "#c2185b", "#5c6bc0",
	"#8d6e63", "#00acc1", "#9c27b0", "#f4511e",
}

var defaultCategories = []model.DiskCategory{
	{Key: "image", Name: "图片", Color: "#0aa3b5", Exts: []string{
		"jpg", "jpeg", "png", "gif", "webp", "bmp", "svg", "tiff", "tif", "heic", "heif",
		"avif", "ico", "psd", "raw", "cr2", "cr3", "nef", "arw", "dng", "orf", "rw2",
	}},
	{Key: "video", Name: "视频", Color: "#da1d23", Exts: []string{
		"mp4", "mkv", "avi", "mov", "wmv", "flv", "webm", "m4v", "mpg", "mpeg",
		"m2ts", "vob", "rmvb", "3gp", "mts",
	}},
	{Key: "audio", Name: "音频", Color: "#ad213e", Exts: []string{
		"mp3", "flac", "wav", "aac", "ogg", "oga", "m4a", "wma", "ape", "opus", "aiff",
		"alac", "mid", "midi", "amr",
	}},
	{Key: "archive", Name: "压缩包", Color: "#ebb40f", Exts: []string{
		"zip", "rar", "7z", "tar", "gz", "bz2", "xz", "zst", "tgz", "tbz", "tbz2", "txz",
		"taz", "lz", "lz4", "lzma", "cab", "jar", "war", "ear",
	}},
	{Key: "document", Name: "文档", Color: "#187a2f", Exts: []string{
		"pdf", "doc", "docx", "xls", "xlsx", "ppt", "pptx", "txt", "md", "markdown", "rtf",
		"odt", "ods", "odp", "csv", "tsv", "epub", "mobi", "azw", "azw3", "pages",
		"numbers", "key",
	}},
	{Key: "code", Name: "代码", Color: "#e65832", Exts: []string{
		"js", "mjs", "cjs", "ts", "tsx", "jsx", "vue", "go", "py", "pyw", "java", "c", "cc",
		"cpp", "cxx", "h", "hpp", "cs", "rs", "rb", "php", "sh", "bash", "zsh", "fish",
		"ps1", "bat", "cmd", "lua", "pl", "r", "kt", "kts", "swift", "dart", "scala",
		"sql", "html", "htm", "css", "scss", "sass", "less", "json", "json5", "yaml",
		"yml", "xml", "toml", "ini", "conf", "cfg", "env",
	}},
	{Key: "package", Name: "安装包", Color: "#a87b64", Exts: []string{
		"exe", "msi", "msix", "apk", "ipa", "deb", "rpm", "pkg", "dmg", "appimage", "snap",
		"flatpak", "iso", "img", "bin",
	}},
}

func seedCategories(tx *sql.Tx) error {
	for index, category := range defaultCategories {
		raw, err := json.Marshal(category.Exts)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(
			`INSERT INTO file_categories (key, name, exts, color, sort_order) VALUES (?, ?, ?, ?, ?)`,
			category.Key, category.Name, string(raw), category.Color, index,
		); err != nil {
			return err
		}
	}
	return nil
}

// Categories 返回当前文件类型分类规则。
func (d *DB) Categories() (model.DiskCategories, error) {
	rows, err := d.sql.Query(`SELECT key, name, exts, color FROM file_categories ORDER BY sort_order ASC, key ASC`)
	if err != nil {
		return model.DiskCategories{}, err
	}
	defer rows.Close()

	out := model.DiskCategories{Categories: []model.DiskCategory{}}
	for rows.Next() {
		var category model.DiskCategory
		var rawExts string
		if err := rows.Scan(&category.Key, &category.Name, &rawExts, &category.Color); err != nil {
			return model.DiskCategories{}, err
		}
		if rawExts != "" {
			_ = json.Unmarshal([]byte(rawExts), &category.Exts)
		}
		if category.Exts == nil {
			category.Exts = []string{}
		}
		out.Categories = append(out.Categories, category)
	}
	return out, rows.Err()
}

// SaveCategories 保存分类规则并在同一事务内重算所有文件的分类。
func (d *DB) SaveCategories(input []model.DiskCategory) (model.DiskCategories, error) {
	d.writeMu.Lock()
	defer d.writeMu.Unlock()

	existing, err := d.Categories()
	if err != nil {
		return model.DiskCategories{}, err
	}
	normalized, err := normalizeCategories(input, existing.Categories)
	if err != nil {
		return model.DiskCategories{}, err
	}

	tx, err := d.sql.Begin()
	if err != nil {
		return model.DiskCategories{}, err
	}
	if _, err := tx.Exec(`DELETE FROM file_categories`); err != nil {
		_ = tx.Rollback()
		return model.DiskCategories{}, err
	}
	for index, category := range normalized {
		raw, merr := json.Marshal(category.Exts)
		if merr != nil {
			_ = tx.Rollback()
			return model.DiskCategories{}, merr
		}
		if _, err := tx.Exec(
			`INSERT INTO file_categories (key, name, exts, color, sort_order) VALUES (?, ?, ?, ?, ?)`,
			category.Key, category.Name, string(raw), category.Color, index,
		); err != nil {
			_ = tx.Rollback()
			return model.DiskCategories{}, err
		}
	}
	if err := recategorizeTx(tx, normalized); err != nil {
		_ = tx.Rollback()
		return model.DiskCategories{}, err
	}
	if err := tx.Commit(); err != nil {
		return model.DiskCategories{}, err
	}
	return model.DiskCategories{Categories: normalized}, nil
}

func normalizeCategories(input []model.DiskCategory, existing []model.DiskCategory) ([]model.DiskCategory, error) {
	if len(input) > maxCategoryCount {
		return nil, invalid("分类数量不能超过 %d 个", maxCategoryCount)
	}

	existingColors := make(map[string]string, len(existing))
	takenKeys := map[string]struct{}{FileCategoryOther: {}}
	for _, category := range existing {
		existingColors[category.Key] = category.Color
		takenKeys[category.Key] = struct{}{}
	}

	names := make(map[string]struct{}, len(input))
	seenKeys := make(map[string]struct{}, len(input))
	extOwners := make(map[string]string)
	usedColors := make(map[string]struct{})
	for _, category := range existing {
		if category.Color != "" {
			usedColors[strings.ToLower(category.Color)] = struct{}{}
		}
	}

	out := make([]model.DiskCategory, 0, len(input))
	totalExts := 0
	for _, raw := range input {
		key := strings.TrimSpace(raw.Key)
		if key == FileCategoryOther {
			return nil, invalid("「其他」为保留分类，不能自定义")
		}
		name := strings.TrimSpace(raw.Name)
		if name == "" {
			return nil, invalid("分类名称不能为空")
		}
		if name == "其他" {
			return nil, invalid("「其他」为保留分类，不能作为分类名称")
		}
		if _, dup := names[name]; dup {
			return nil, invalid("分类名称重复: %s", name)
		}
		names[name] = struct{}{}

		exts := make([]string, 0, len(raw.Exts))
		seenExts := make(map[string]struct{}, len(raw.Exts))
		for _, rawExt := range raw.Exts {
			ext, err := normalizeExt(rawExt)
			if err != nil {
				return nil, invalid("分类「%s」的后缀无效: %s", name, rawExt)
			}
			if ext == "" {
				continue
			}
			if _, dup := seenExts[ext]; dup {
				continue
			}
			seenExts[ext] = struct{}{}
			if owner, exists := extOwners[ext]; exists {
				return nil, invalid("后缀 %s 同时属于「%s」和「%s」", ext, owner, name)
			}
			extOwners[ext] = name
			totalExts++
			if totalExts > maxCategoryExts {
				return nil, invalid("后缀总数不能超过 %d 个", maxCategoryExts)
			}
			exts = append(exts, ext)
		}

		if key == "" {
			key = nextCategoryKey(takenKeys)
			takenKeys[key] = struct{}{}
			seenKeys[key] = struct{}{}
		} else {
			if _, dup := seenKeys[key]; dup {
				return nil, invalid("分类标识重复: %s", key)
			}
			seenKeys[key] = struct{}{}
			takenKeys[key] = struct{}{}
		}

		color, err := normalizeColor(raw.Color)
		if err != nil {
			return nil, invalid("分类「%s」的颜色无效: %s", name, raw.Color)
		}
		if color == "" {
			if existingColor := existingColors[key]; existingColor != "" {
				color = existingColor
			} else {
				color = pickCategoryColor(usedColors, len(out))
			}
		}
		usedColors[strings.ToLower(color)] = struct{}{}

		out = append(out, model.DiskCategory{
			Key:   key,
			Name:  name,
			Exts:  exts,
			Color: color,
		})
	}
	return out, nil
}

func normalizeExt(raw string) (string, error) {
	ext := strings.Trim(strings.ToLower(strings.TrimSpace(raw)), ".")
	if ext == "" {
		return "", nil
	}
	if len(ext) > maxExtLength {
		return "", fmt.Errorf("too long")
	}
	for i := 0; i < len(ext); i++ {
		c := ext[i]
		alnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if alnum {
			continue
		}
		if i > 0 && (c == '.' || c == '-' || c == '+' || c == '_') {
			continue
		}
		return "", fmt.Errorf("invalid character")
	}
	return ext, nil
}

func normalizeColor(raw string) (string, error) {
	color := strings.ToLower(strings.TrimSpace(raw))
	if color == "" {
		return "", nil
	}
	if len(color) != 7 || color[0] != '#' {
		return "", fmt.Errorf("invalid color")
	}
	for i := 1; i < len(color); i++ {
		c := color[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", fmt.Errorf("invalid color")
		}
	}
	return color, nil
}

func nextCategoryKey(taken map[string]struct{}) string {
	for index := 1; ; index++ {
		key := fmt.Sprintf("custom-%d", index)
		if _, exists := taken[key]; !exists {
			return key
		}
	}
}

func pickCategoryColor(used map[string]struct{}, index int) string {
	for _, color := range categoryPalette {
		if _, exists := used[strings.ToLower(color)]; !exists {
			return color
		}
	}
	return categoryPalette[index%len(categoryPalette)]
}

func invalid(format string, args ...any) error {
	return &model.InvalidError{Message: fmt.Sprintf(format, args...)}
}

func recategorizeTx(tx *sql.Tx, categories []model.DiskCategory) error {
	type rule struct {
		ext string
		key string
	}
	rules := make([]rule, 0)
	for _, category := range categories {
		for _, ext := range category.Exts {
			rules = append(rules, rule{ext: ext, key: category.Key})
		}
	}
	if len(rules) == 0 {
		_, err := tx.Exec(`UPDATE disk_nodes SET category = ? WHERE is_dir = 0`, FileCategoryOther)
		return err
	}
	sort.SliceStable(rules, func(i, j int) bool {
		return len(rules[i].ext) > len(rules[j].ext)
	})

	var query strings.Builder
	query.WriteString("UPDATE disk_nodes SET category = CASE")
	args := make([]any, 0, len(rules)*2+1)
	for _, item := range rules {
		query.WriteString(" WHEN lower(name) LIKE ? ESCAPE '!' THEN ?")
		args = append(args, "%."+escapeLike(item.ext), item.key)
	}
	query.WriteString(" ELSE ? END WHERE is_dir = 0")
	args = append(args, FileCategoryOther)
	_, err := tx.Exec(query.String(), args...)
	return err
}

func escapeLike(value string) string {
	replacer := strings.NewReplacer("!", "!!", "%", "!%", "_", "!_")
	return replacer.Replace(value)
}

type extRule struct {
	ext string
	key string
}

type fileClassifier struct {
	byExt    map[string]string
	compound []extRule
}

func newFileClassifier(categories []model.DiskCategory) *fileClassifier {
	c := &fileClassifier{byExt: make(map[string]string)}
	for _, category := range categories {
		for _, raw := range category.Exts {
			ext := strings.Trim(strings.ToLower(strings.TrimSpace(raw)), ".")
			if ext == "" {
				continue
			}
			if strings.Contains(ext, ".") {
				c.compound = append(c.compound, extRule{ext: ext, key: category.Key})
				continue
			}
			c.byExt[ext] = category.Key
		}
	}
	sort.SliceStable(c.compound, func(i, j int) bool {
		return len(c.compound[i].ext) > len(c.compound[j].ext)
	})
	return c
}

func (c *fileClassifier) classify(name string) string {
	if c == nil {
		return FileCategoryOther
	}
	lower := strings.ToLower(name)
	for _, rule := range c.compound {
		if strings.HasSuffix(lower, "."+rule.ext) {
			return rule.key
		}
	}
	ext := strings.TrimPrefix(filepath.Ext(lower), ".")
	if ext == "" {
		return FileCategoryOther
	}
	if key, ok := c.byExt[ext]; ok {
		return key
	}
	return FileCategoryOther
}
