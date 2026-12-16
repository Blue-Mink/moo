package platform

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// wizardFileItem 只取 type=="file" 校验需要的字段。
type wizardFileItem struct {
	Type      string `json:"type"`
	Field     string `json:"field"`
	Label     string `json:"label"`
	Directory *bool  `json:"directory"`
	Accept    string `json:"accept"`
}

type wizardFileStep struct {
	Items []wizardFileItem `json:"items"`
}

// ValidateWizardFileParams 校验 type=="file" 向导字段的提交参数。
// 只检查 content 中声明为 file 且参数非空的字段；未知/非 file 字段不碰；
// 必填/缺项仍由既有 unsatisfiedRequired / AutoFill 逻辑处理。
func ValidateWizardFileParams(content json.RawMessage, params []WizardParam) error {
	return validateWizardFileParamsWithRoot(content, params, nil)
}

// validateWizardFileParamsWithRoot 是 ValidateWizardFileParams 的可测内核；
// rootOf 用于单测把 volN 映射到临时目录（nil = 真实 /volN）。
func validateWizardFileParamsWithRoot(content json.RawMessage, params []WizardParam, rootOf func(string) string) error {
	if len(strings.TrimSpace(string(content))) == 0 || strings.TrimSpace(string(content)) == "null" {
		return nil
	}
	var steps []wizardFileStep
	if err := json.Unmarshal(content, &steps); err != nil {
		return fmt.Errorf("解析安装向导定义失败: %w", err)
	}
	values := make(map[string]string, len(params))
	for _, p := range params {
		values[p.Key] = p.Value
	}
	for _, st := range steps {
		for _, it := range st.Items {
			if it.Type != "file" || it.Field == "" {
				continue
			}
			raw, ok := values[it.Field]
			if !ok || strings.TrimSpace(raw) == "" {
				continue
			}
			if err := validateWizardFilePath(raw, it.Directory, it.Accept, rootOf); err != nil {
				name := it.Label
				if name == "" {
					name = it.Field
				}
				return fmt.Errorf("向导字段「%s」无效：%w", name, err)
			}
		}
	}
	return nil
}

// IsVolumeName reports whether v looks like a fnOS volume name (vol1, vol2 ...).
func IsVolumeName(v string) bool {
	if len(v) < 4 || !strings.HasPrefix(v, "vol") {
		return false
	}
	d := v[3:]
	if d[0] < '1' || d[0] > '9' {
		return false
	}
	for i := 1; i < len(d); i++ {
		if d[i] < '0' || d[i] > '9' {
			return false
		}
	}
	return true
}

// ParseUserVolumePath validates the fnOS user-visible path rules shared by
// wizard file fields and the admin path browser: absolute, normalized, under
// /vol[1-9][0-9]*, and the first component under the volume must not be
// docker, _*, or @app* (@appshare is allowed). The returned parts may be
// empty for the volume root (browser navigation only).
func ParseUserVolumePath(p string) (string, []string, error) {
	if p == "" {
		return "", nil, errors.New("路径不能为空")
	}
	if strings.ContainsRune(p, '\x00') {
		return "", nil, errors.New("路径包含非法字符")
	}
	if !strings.HasPrefix(p, "/") {
		return "", nil, errors.New("必须是绝对路径")
	}
	if filepath.Clean(p) != p || p == "/" {
		return "", nil, errors.New("路径必须为规范化的绝对路径（不能包含 ..、. 或重复斜杠）")
	}
	parts := strings.Split(strings.TrimPrefix(p, "/"), "/")
	if len(parts) == 0 || !IsVolumeName(parts[0]) {
		return "", nil, errors.New("路径必须是位于 /volN（N≥1）存储卷下的绝对路径")
	}
	vol := parts[0]
	rest := parts[1:]
	if len(rest) > 0 {
		if err := checkVolumeFirstLevel(rest[0]); err != nil {
			return "", nil, err
		}
	}
	return vol, rest, nil
}

func checkVolumeFirstLevel(name string) error {
	if name == "" || name == "." || name == ".." {
		return errors.New("路径不合法")
	}
	if name == "docker" {
		return errors.New("不能选择 docker 目录")
	}
	if strings.HasPrefix(name, ".") {
		return errors.New("不能选择隐藏目录")
	}
	if strings.HasPrefix(name, "_") {
		return errors.New("不能选择以 _ 开头的系统目录")
	}
	if strings.HasPrefix(name, "@app") && name != "@appshare" {
		return errors.New("不能选择 @app 开头的系统目录（@appshare 除外）")
	}
	return nil
}

// ResolveUserVolumePath validates p, stats it and resolves symlinks to make
// sure the final target stays inside the same volume and keeps the first-level
// restrictions. rootOf maps "vol1" to its filesystem root; nil means "/"+vol.
// The returned clean path is the logical /volN/... path, resolved is the
// symlink-resolved filesystem path.
func ResolveUserVolumePath(p string, rootOf func(string) string) (clean, resolved string, info fs.FileInfo, err error) {
	vol, parts, err := ParseUserVolumePath(p)
	if err != nil {
		return "", "", nil, err
	}
	root := "/" + vol
	if rootOf != nil {
		root = rootOf(vol)
	}
	if strings.TrimSpace(root) == "" {
		return "", "", nil, fmt.Errorf("存储卷 /%s 根路径为空", vol)
	}
	root = filepath.Clean(root)
	rinfo, err := os.Stat(root)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", "", nil, fmt.Errorf("存储卷 /%s 不存在: %w", vol, err)
		}
		return "", "", nil, fmt.Errorf("无法访问存储卷 /%s: %w", vol, err)
	}
	if !rinfo.IsDir() {
		return "", "", nil, fmt.Errorf("存储卷 /%s 不是目录", vol)
	}
	rootResolved, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", "", nil, fmt.Errorf("无法解析存储卷 /%s: %w", vol, err)
	}
	if len(parts) == 0 {
		return p, rootResolved, rinfo, nil
	}
	actual := filepath.Join(append([]string{root}, parts...)...)
	info, err = os.Stat(actual)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", "", nil, fmt.Errorf("路径不存在: %s: %w", p, err)
		}
		return "", "", nil, fmt.Errorf("无法访问路径 %s: %w", p, err)
	}
	resolved, err = filepath.EvalSymlinks(actual)
	if err != nil {
		return "", "", nil, fmt.Errorf("无法解析路径 %s 的符号链接: %w", p, err)
	}
	prefix := rootResolved + string(filepath.Separator)
	if resolved == rootResolved || !strings.HasPrefix(resolved, prefix) {
		return "", "", nil, fmt.Errorf("路径经符号链接跳出了存储卷 /%s: %s", vol, p)
	}
	rel := strings.TrimPrefix(resolved, prefix)
	relParts := strings.Split(rel, "/")
	if len(relParts) == 0 || relParts[0] == "" || relParts[0] == "." || relParts[0] == ".." {
		return "", "", nil, fmt.Errorf("路径解析结果不合法: %s", p)
	}
	if err := checkVolumeFirstLevel(relParts[0]); err != nil {
		return "", "", nil, fmt.Errorf("%s（符号链接目标首层目录不允许）", err)
	}
	return p, resolved, info, nil
}

// MatchWizardAccept reports whether filename matches a comma-separated
// extension/suffix list (case-insensitive). Empty accept allows all. Supports
// ".json", "json" and "*.json"; MIME-like entries are ignored.
func MatchWizardAccept(name, accept string) bool {
	accept = strings.TrimSpace(accept)
	if accept == "" {
		return true
	}
	lower := strings.ToLower(name)
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(lower), "."))
	for _, tok := range strings.Split(accept, ",") {
		tok = strings.ToLower(strings.TrimSpace(tok))
		if tok == "" || strings.Contains(tok, "/") {
			continue
		}
		if strings.HasPrefix(tok, "*.") {
			tok = tok[1:]
		}
		if strings.HasPrefix(tok, ".") {
			if strings.HasSuffix(lower, tok) {
				return true
			}
		} else if ext == tok || strings.HasSuffix(lower, "."+tok) {
			return true
		}
	}
	return false
}

func validateWizardFilePath(raw string, directory *bool, accept string, rootOf func(string) string) error {
	vol, parts, err := ParseUserVolumePath(raw)
	if err != nil {
		return err
	}
	if len(parts) == 0 {
		return fmt.Errorf("路径必须位于存储卷 /%s/<子目录> 下（不能选择卷根）", vol)
	}
	_, _, info, err := ResolveUserVolumePath(raw, rootOf)
	if err != nil {
		return err
	}
	switch {
	case directory != nil && *directory:
		if !info.IsDir() {
			return errors.New("必须选择文件夹")
		}
	case directory != nil && !*directory:
		if !info.Mode().IsRegular() {
			return errors.New("必须选择普通文件（不能选择文件夹）")
		}
		if !MatchWizardAccept(filepath.Base(raw), accept) {
			return fmt.Errorf("文件类型不在允许范围（%s）", accept)
		}
	default:
		if !info.IsDir() && !info.Mode().IsRegular() {
			return errors.New("只能选择文件夹或普通文件")
		}
	}
	return nil
}
