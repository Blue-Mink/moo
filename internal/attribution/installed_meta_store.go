package attribution

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"strings"
)

type installedMetaFile struct {
	SchemaVersion int                      `json:"schema_version"`
	Entries       map[string]InstalledFact `json:"entries"`
}

func (m *InstalledMeta) loadLocked() {
	if m.loaded {
		return
	}
	m.loaded = true
	if m.entries == nil {
		m.entries = map[string]InstalledFact{}
	}
	if m.path == "" {
		return
	}
	b, err := os.ReadFile(m.path)
	if err != nil {
		return // 不存在/不可读 = 空缓存（缓存语义，不报错）
	}
	var f installedMetaFile
	if err := json.Unmarshal(b, &f); err != nil || f.SchemaVersion != schemaVersion {
		log.Printf("[attribution] 已装事实缓存损坏或版本不匹配，按空缓存继续: %v", err)
		return
	}
	for k, v := range f.Entries {
		if strings.TrimSpace(k) == "" {
			continue
		}
		if strings.TrimSpace(v.Distributor) == "" && strings.TrimSpace(v.Maintainer) == "" {
			continue
		}
		m.entries[k] = v
	}
}

func (m *InstalledMeta) saveLocked() {
	if m.path == "" {
		return
	}
	f := installedMetaFile{SchemaVersion: schemaVersion, Entries: m.entries}
	b, err := json.Marshal(f)
	if err != nil {
		log.Printf("[attribution] 已装事实缓存序列化失败: %v", err)
		return
	}
	dir := filepath.Dir(m.path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		log.Printf("[attribution] 已装事实缓存目录创建失败 %s: %v", dir, err)
		return
	}
	tmp := m.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		log.Printf("[attribution] 已装事实缓存写入失败 %s: %v", tmp, err)
		return
	}
	if err := os.Rename(tmp, m.path); err != nil {
		log.Printf("[attribution] 已装事实缓存落盘失败 %s: %v", m.path, err)
		_ = os.Remove(tmp)
	}
}
