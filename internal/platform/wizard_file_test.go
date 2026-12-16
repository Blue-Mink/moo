package platform

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseUserVolumePathRules0680(t *testing.T) {
	valid := []string{"/vol1", "/vol1/media", "/vol2/1000/a", "/vol12/x", "/vol1/@appshare"}
	for _, p := range valid {
		if _, _, err := ParseUserVolumePath(p); err != nil {
			t.Fatalf("合法路径 %q 被拒: %v", p, err)
		}
	}
	invalid := []string{
		"", "vol1/a", "/", "/vol0/a", "/vol/a", "/vol01/a", "/vol1/",
		"/vol1/../etc", "/vol1/./a", "/vol1//a", "/vol1/a/",
		"/vol1/docker", "/vol1/docker/a", "/vol1/_appdata", "/vol1/_x/a",
		"/vol1/@appdata/a", "/vol1/@appcenter", "/vol1/.hidden", "/vol1/a\x00b",
	}
	for _, p := range invalid {
		if _, _, err := ParseUserVolumePath(p); err == nil {
			t.Fatalf("非法路径 %q 应被拒", p)
		}
	}
}

func TestMatchWizardAccept0680(t *testing.T) {
	cases := []struct {
		name, accept string
		want         bool
	}{
		{"a.any", "", true},
		{"a.JSON", ".json", true},
		{"a.json", "json", true},
		{"a.txt", ".json,.yaml", false},
		{"a.yaml", "json, yaml", true},
		{"a.pdf", "*.pdf", true},
		{"x.tar.gz", ".tar.gz", true},
		{"a.png", "image/png", false},
	}
	for _, c := range cases {
		if got := MatchWizardAccept(c.name, c.accept); got != c.want {
			t.Fatalf("MatchWizardAccept(%q,%q)=%v want %v", c.name, c.accept, got, c.want)
		}
	}
}

func setupWizardVolume0680(t *testing.T) (string, func(string) string) {
	t.Helper()
	root := t.TempDir()
	vol := filepath.Join(root, "vol1")
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(os.MkdirAll(filepath.Join(vol, "media", "sub"), 0o755))
	must(os.MkdirAll(filepath.Join(vol, "docker"), 0o755))
	must(os.MkdirAll(filepath.Join(vol, "@appdata"), 0o755))
	must(os.WriteFile(filepath.Join(vol, "media", "data.json"), []byte("{}"), 0o644))
	must(os.WriteFile(filepath.Join(vol, "media", "data.txt"), []byte("x"), 0o644))
	outside := filepath.Join(root, "outside")
	must(os.MkdirAll(outside, 0o755))
	must(os.WriteFile(filepath.Join(outside, "secret.json"), []byte("{}"), 0o644))
	must(os.Symlink(outside, filepath.Join(vol, "link")))
	return root, func(v string) string {
		if v == "vol1" {
			return vol
		}
		return filepath.Join(root, v)
	}
}

func TestValidateWizardFilePath0680(t *testing.T) {
	root, rootOf := setupWizardVolume0680(t)
	_ = root
	dirT, fileF := true, false
	cases := []struct {
		name string
		path string
		dir  *bool
		acc  string
		ok   bool
	}{
		{"目录可写", "/vol1/media", &dirT, "", true},
		{"目录字段拒文件", "/vol1/media/data.json", &dirT, "", false},
		{"文件字段接受文件", "/vol1/media/data.json", &fileF, ".json", true},
		{"文件字段 accept 不符", "/vol1/media/data.json", &fileF, ".txt", false},
		{"文件字段拒目录", "/vol1/media", &fileF, "", false},
		{"未声明 directory 兜底", "/vol1/media/data.json", nil, "", true},
		{"卷根不可选", "/vol1", &dirT, "", false},
		{"不存在", "/vol1/nope", &dirT, "", false},
		{"docker 禁止", "/vol1/docker", &dirT, "", false},
		{"@appdata 禁止", "/vol1/@appdata", &dirT, "", false},
		{"符号链接逃逸", "/vol1/link", &dirT, "", false},
		{"符号链接内文件逃逸", "/vol1/link/secret.json", &fileF, ".json", false},
	}
	for _, c := range cases {
		err := validateWizardFilePath(c.path, c.dir, c.acc, rootOf)
		if (err == nil) != c.ok {
			t.Fatalf("%s: path=%q err=%v want ok=%v", c.name, c.path, err, c.ok)
		}
	}
}

func TestValidateWizardFileParams0680(t *testing.T) {
	_, rootOf := setupWizardVolume0680(t)
	content := json.RawMessage(`[
	  {"stepTitle":"a","items":[
	    {"type":"file","field":"wizard_dir","label":"目录","directory":true},
	    {"type":"file","field":"wizard_cfg","label":"配置文件","directory":false,"accept":".json"},
	    {"type":"text","field":"wizard_text","label":"文本"}
	  ]}
	]`)
	good := []WizardParam{
		{Key: "wizard_dir", Value: "/vol1/media"},
		{Key: "wizard_cfg", Value: "/vol1/media/data.json"},
	}
	check := func(name string, params []WizardParam, wantErr string) {
		t.Helper()
		err := validateWizardFileParamsWithRoot(content, params, rootOf)
		if wantErr == "" {
			if err != nil {
				t.Fatalf("%s: 不应报错: %v", name, err)
			}
			return
		}
		if err == nil || !strings.Contains(err.Error(), wantErr) {
			t.Fatalf("%s: err=%v 期望含 %q", name, err, wantErr)
		}
	}
	check("合法提交", good, "")
	check("空参数跳过", nil, "")
	check("空值跳过", []WizardParam{{Key: "wizard_dir", Value: "  "}}, "")
	check("非 file 字段不碰", append([]WizardParam{}, append(good, WizardParam{Key: "wizard_text", Value: "/etc/passwd"})...), "")
	check("未知字段不碰", append([]WizardParam{}, append(good, WizardParam{Key: "other", Value: "/etc/passwd"})...), "")
	check("目录必须是目录", []WizardParam{{Key: "wizard_dir", Value: "/vol1/media/data.json"}}, "目录")
	check("accept 不符", []WizardParam{{Key: "wizard_cfg", Value: "/vol1/media/data.txt"}}, "文件类型")
	check("绝对路径非法", []WizardParam{{Key: "wizard_dir", Value: "/etc"}}, "绝对路径")
	check("卷根不可选", []WizardParam{{Key: "wizard_dir", Value: "/vol1"}}, "卷")
	check("空 content", nil, "")
	if err := ValidateWizardFileParams(json.RawMessage(`null`), good); err != nil {
		t.Fatalf("null content 应跳过: %v", err)
	}
}
