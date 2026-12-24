package browser

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
)

// DiskStorage 把 localStorage 与 Cookie 按 origin 持久化到本地 JSON 文件。
type DiskStorage struct {
	Dir string
}

// NewDiskStorage 创建默认存储后端（%LOCALAPPDATA%/miniBrowser/storage）。
func NewDiskStorage() *DiskStorage {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		base = os.TempDir()
	}
	dir := filepath.Join(base, "miniBrowser", "storage")
	_ = os.MkdirAll(dir, 0o755)
	return &DiskStorage{Dir: dir}
}

func (ds *DiskStorage) path(kind, origin string) string {
	sum := sha256.Sum256([]byte(origin))
	return filepath.Join(ds.Dir, kind+"-"+hex.EncodeToString(sum[:8])+".json")
}

// Load 读取指定命名空间与 origin 的键值对。
func (ds *DiskStorage) Load(kind, origin string) map[string]string {
	if ds == nil || ds.Dir == "" {
		return nil
	}
	data, err := os.ReadFile(ds.path(kind, origin))
	if err != nil {
		return nil
	}
	var m map[string]string
	if err := json.Unmarshal(data, &m); err != nil {
		return nil
	}
	return m
}

// Save 写入指定命名空间与 origin 的键值对。
func (ds *DiskStorage) Save(kind, origin string, data map[string]string) {
	if ds == nil || ds.Dir == "" {
		return
	}
	_ = os.MkdirAll(ds.Dir, 0o755)
	buf, err := json.Marshal(data)
	if err != nil {
		return
	}
	_ = os.WriteFile(ds.path(kind, origin), buf, 0o644)
}
