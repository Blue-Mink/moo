package attribution

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type ledgerFile struct {
	SchemaVersion int              `json:"schema_version"`
	Entries       map[string]Entry `json:"entries"`
}

func (l *Ledger) loadLocked() {
	if l.loaded {
		return
	}
	l.loaded = true
	if l.entries == nil {
		l.entries = map[string]Entry{}
	}
	if l.path == "" {
		return
	}
	b, err := os.ReadFile(l.path)
	if err != nil {
		return // 不存在/不可读 = 空账本（缓存语义，不报错）
	}
	var f ledgerFile
	if err := json.Unmarshal(b, &f); err != nil || f.SchemaVersion != schemaVersion {
		log.Printf("[attribution] 安装账本损坏或版本不匹配，按空账本继续: %v", err)
		return
	}
	for k, v := range f.Entries {
		if strings.TrimSpace(k) != "" && strings.TrimSpace(v.Source) != "" && strings.TrimSpace(v.Version) != "" {
			l.entries[k] = v
		}
	}
}

func (l *Ledger) saveLocked() {
	if l.path == "" {
		return
	}
	f := ledgerFile{SchemaVersion: schemaVersion, Entries: l.entries}
	b, err := json.Marshal(f)
	if err != nil {
		log.Printf("[attribution] 安装账本序列化失败: %v", err)
		return
	}
	dir := filepath.Dir(l.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("[attribution] 安装账本目录创建失败 %s: %v", dir, err)
		return
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Printf("[attribution] 安装账本写入失败 %s: %v", tmp, err)
		return
	}
	if err := os.Rename(tmp, l.path); err != nil {
		log.Printf("[attribution] 安装账本落盘失败 %s: %v", l.path, err)
		_ = os.Remove(tmp)
	}
}
