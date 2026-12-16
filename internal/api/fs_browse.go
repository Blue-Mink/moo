package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"moo/internal/platform"
)

// 可测试缝：生产 = /volN 实际目录；单测可替换为临时目录树。
var (
	fsBrowseVolRoot     = func(vol string) string { return "/" + vol }
	fsBrowseVolumeNames = defaultFsBrowseVolumeNames
)

func defaultFsBrowseVolumeNames() []string {
	des, err := os.ReadDir("/")
	if err != nil {
		return nil
	}
	var names []string
	for _, de := range des {
		if platform.IsVolumeName(de.Name()) {
			names = append(names, de.Name())
		}
	}
	sort.Slice(names, func(i, j int) bool {
		return fsVolumeNumber(names[i]) < fsVolumeNumber(names[j])
	})
	return names
}

func fsVolumeNumber(name string) int {
	n, _ := strconv.Atoi(strings.TrimPrefix(name, "vol"))
	return n
}

type fsBrowseEntry struct {
	Name string `json:"name"`
	Path string `json:"path"`
	Type string `json:"type"`
}

type fsBrowseResponse struct {
	Path    string          `json:"path"`
	Parent  string          `json:"parent"`
	Mode    string          `json:"mode"`
	Entries []fsBrowseEntry `json:"entries"`
}

// fsBrowse GET /api/fs/browse?path=/&mode=dir|file&accept=.json,.yaml
// 管理员只读目录浏览：根 / 返回已存在的 /volN 虚拟条目；其它路径只允许
// 符合共享路径规则的 /volN/... 真实目录（含 /volN 卷根用于进入子目录），
// 列目录时跳过隐藏项、被禁首层与符号链接逃逸项。
func (s *Server) fsBrowse(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rawPath := strings.TrimSpace(q.Get("path"))
	if rawPath == "" {
		rawPath = "/"
	}
	mode := strings.TrimSpace(q.Get("mode"))
	if mode == "" {
		mode = "dir"
	}
	if mode != "dir" && mode != "file" {
		writeErr(w, http.StatusBadRequest, errors.New("mode 只支持 dir 或 file"))
		return
	}
	accept := strings.TrimSpace(q.Get("accept"))
	if mode != "file" {
		accept = ""
	}
	resp := fsBrowseResponse{Path: rawPath, Mode: mode, Entries: []fsBrowseEntry{}}
	if rawPath == "/" {
		for _, vol := range fsBrowseVolumeNames() {
			if !platform.IsVolumeName(vol) {
				continue
			}
			fi, err := os.Stat(fsBrowseVolRoot(vol))
			if err != nil || !fi.IsDir() {
				continue
			}
			resp.Entries = append(resp.Entries, fsBrowseEntry{Name: vol, Path: "/" + vol, Type: "dir"})
		}
		writeJSON(w, resp)
		return
	}
	_, parts, err := platform.ParseUserVolumePath(rawPath)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	clean, realPath, info, err := platform.ResolveUserVolumePath(rawPath, fsBrowseVolRoot)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, fs.ErrNotExist) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err)
		return
	}
	if !info.IsDir() {
		writeErr(w, http.StatusBadRequest, errors.New("只能浏览目录"))
		return
	}
	resp.Path = clean
	if len(parts) == 0 {
		resp.Parent = "/"
	} else {
		resp.Parent = path.Dir(clean)
		if resp.Parent == "." || resp.Parent == "" {
			resp.Parent = "/"
		}
	}
	des, err := os.ReadDir(realPath)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, errors.New("读取目录失败: "+err.Error()))
		return
	}
	for _, de := range des {
		name := de.Name()
		if strings.HasPrefix(name, ".") {
			continue
		}
		child := path.Join(clean, name)
		_, _, fi, rerr := platform.ResolveUserVolumePath(child, fsBrowseVolRoot)
		if rerr != nil {
			continue
		}
		if fi.IsDir() {
			resp.Entries = append(resp.Entries, fsBrowseEntry{Name: name, Path: child, Type: "dir"})
			continue
		}
		if mode == "file" && fi.Mode().IsRegular() && platform.MatchWizardAccept(name, accept) {
			resp.Entries = append(resp.Entries, fsBrowseEntry{Name: name, Path: child, Type: "file"})
		}
	}
	sort.Slice(resp.Entries, func(i, j int) bool {
		di := resp.Entries[i].Type == "dir"
		dj := resp.Entries[j].Type == "dir"
		if di != dj {
			return di
		}
		li := strings.ToLower(resp.Entries[i].Name)
		lj := strings.ToLower(resp.Entries[j].Name)
		if li != lj {
			return li < lj
		}
		return resp.Entries[i].Name < resp.Entries[j].Name
	})
	writeJSON(w, resp)
}

// fsMkdirRequest 是 POST /api/fs/mkdir 的请求体。
type fsMkdirRequest struct {
	Parent string `json:"parent"`
	Name   string `json:"name"`
}

// validateMkdirName 校验单段文件夹名：去首尾空白后非空、≤128 字符、
// 不含 / \ 控制字符/NUL、不为 . / ..、不以 . 开头（隐藏目录会被浏览跳过）。
func validateMkdirName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", errors.New("文件夹名不能为空")
	}
	if !utf8.ValidString(name) {
		return "", errors.New("文件夹名包含非法字符")
	}
	if utf8.RuneCountInString(name) > 128 || len(name) > 255 {
		return "", errors.New("文件夹名过长（最多 128 字符）")
	}
	if name == "." || name == ".." {
		return "", errors.New("文件夹名不能是 . 或 ..")
	}
	if strings.HasPrefix(name, ".") {
		return "", errors.New("文件夹名不能以 . 开头（隐藏目录）")
	}
	for _, r := range name {
		if r == '/' || r == '\\' || r == 0 || unicode.IsControl(r) {
			return "", errors.New("文件夹名包含非法字符（不能含路径分隔符或控制字符）")
		}
	}
	return name, nil
}

// fsMkdir POST /api/fs/mkdir：管理员在 /volN 内新建文件夹。
// 请求 {"parent":"/vol1/...","name":"新建文件夹"}，响应 {"path":"/vol1/.../新建文件夹"}。
// 复用 fsBrowse 的路径解析/符号链接逃逸防护；在解析后的真实父目录下直接 os.Mkdir
// （存在即失败 → 409，避免先 Stat 再创建之间的 TOCTOU）。
func (s *Server) fsMkdir(w http.ResponseWriter, r *http.Request) {
	var req fsMkdirRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		writeErr(w, http.StatusBadRequest, errors.New("请求体格式错误: "+err.Error()))
		return
	}
	parentRaw := strings.TrimSpace(req.Parent)
	if parentRaw == "" {
		writeErr(w, http.StatusBadRequest, errors.New("缺少 parent 参数"))
		return
	}
	if parentRaw == "/" {
		writeErr(w, http.StatusBadRequest, errors.New("不能在根目录创建文件夹"))
		return
	}
	if _, _, err := platform.ParseUserVolumePath(parentRaw); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	cleanParent, realParent, info, err := platform.ResolveUserVolumePath(parentRaw, fsBrowseVolRoot)
	if err != nil {
		status := http.StatusBadRequest
		if errors.Is(err, fs.ErrNotExist) {
			status = http.StatusNotFound
		}
		writeErr(w, status, err)
		return
	}
	if !info.IsDir() {
		writeErr(w, http.StatusBadRequest, errors.New("parent 必须是目录"))
		return
	}
	name, err := validateMkdirName(req.Name)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	target := path.Join(cleanParent, name)
	// 构造出的逻辑目标路径必须继续满足 /volN 首层规则（docker/_/@app 等）。
	if _, _, err := platform.ParseUserVolumePath(target); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	// 在符号链接解析后的真实父目录下创建（已保证落在同一存储卷内）。
	if err := os.Mkdir(filepath.Join(realParent, name), 0o755); err != nil {
		switch {
		case errors.Is(err, fs.ErrExist):
			writeErr(w, http.StatusConflict, fmt.Errorf("目标已存在（文件或文件夹）: %s", target))
		case errors.Is(err, fs.ErrPermission):
			writeErr(w, http.StatusInternalServerError, fmt.Errorf("创建文件夹失败（权限不足）: %s", target))
		default:
			writeErr(w, http.StatusInternalServerError, fmt.Errorf("创建文件夹失败: %v", err))
		}
		return
	}
	writeJSON(w, map[string]any{"path": target})
}
