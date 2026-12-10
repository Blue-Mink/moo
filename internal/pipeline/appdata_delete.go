package pipeline

// 0.6.615（用户令）：卸载弹窗「删除数据」的落地实现。
//
// 背景：平台 uninstall 任务的 wizard_delete_data 在实测的 fnOS 版本上不生效
// （夹具应用卸载成功，但 /vol1/@appdata/<app> 仍在；字符串 / 布尔 / wizards 数组
// 三种载荷都试过）。用户的选择不能就这么丢掉，所以卸载成功后由 Moo 自己按 appname
// 精确删除数据目录。
//
// 安全边界（任何一条不满足就跳过 / 报错，绝不盲删）：
//  1. appname 必须是裸名字：非空、不是 . / ..、无 / \ NUL、不含 ".."；
//  2. 只认 <卷>/@appdata 这一层，且 @appdata 的父目录必须形如 /vol<数字>（生产路径）；
//  3. @appdata 先 EvalSymlinks，解析后仍必须满足规则 2（防符号链接换根）；
//  4. 目标是符号链接 → 跳过（只删真目录，不跟随链接）。

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var volumeRootPattern = regexp.MustCompile(`^/vol[0-9]+$`)

// 0.6.616（审计 C1）：测试缝。生产默认值不变；单测可替换成临时目录，
// 从而覆盖「公开入口 RemoveAppDataDirs」而不是只测内部函数。
var (
	appDataParentsFn = defaultAppDataParents
	appDataParentOK  = productionDataParentOK
)

func defaultAppDataParents() ([]string, error) {
	return filepath.Glob("/vol[0-9]*/@appdata")
}

// RemoveAppDataDirs 删除 /vol<N>/@appdata/<appname>，返回实际删掉的路径。
// 目录不存在视为成功（平台可能已经删过）。
func RemoveAppDataDirs(appname string) ([]string, error) {
	parents, err := appDataParentsFn()
	if err != nil {
		return nil, err
	}
	return removeAppDataDirsIn(appname, parents, appDataParentOK)
}

func productionDataParentOK(p string) bool {
	return filepath.Base(p) == "@appdata" && volumeRootPattern.MatchString(filepath.Dir(p))
}

func removeAppDataDirsIn(appname string, parents []string, parentOK func(string) bool) ([]string, error) {
	if !validAppDataName(appname) {
		return nil, fmt.Errorf("应用名不安全，拒绝删除数据目录: %q", appname)
	}
	var removed, errs []string
	for _, parent := range parents {
		if parent == "" || !parentOK(parent) {
			continue
		}
		real, err := filepath.EvalSymlinks(parent)
		if err != nil || !parentOK(real) {
			continue // @appdata 不存在 / 坏链 / 解析后跑到别的树 → 跳过
		}
		target := filepath.Join(real, appname)
		if filepath.Dir(target) != real || filepath.Base(target) != appname {
			continue
		}
		fi, err := os.Lstat(target)
		if err != nil {
			if !os.IsNotExist(err) {
				errs = append(errs, fmt.Sprintf("%s: %v", target, err))
			}
			continue
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			log.Printf("[uninstall] 跳过符号链接数据目录 %s（不跟随链接删除）", target)
			continue
		}
		if !fi.IsDir() {
			errs = append(errs, fmt.Sprintf("%s: 不是目录", target))
			continue
		}
		if err := os.RemoveAll(target); err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", target, err))
			continue
		}
		removed = append(removed, target)
		log.Printf("[uninstall] 已删除应用数据目录 %s", target)
	}
	if len(errs) > 0 {
		return removed, fmt.Errorf("%s", strings.Join(errs, "; "))
	}
	return removed, nil
}

func validAppDataName(name string) bool {
	if name == "" || name == "." || name == ".." || len(name) > 128 {
		return false
	}
	if strings.ContainsAny(name, "/\\\x00") {
		return false
	}
	return !strings.Contains(name, "..")
}
