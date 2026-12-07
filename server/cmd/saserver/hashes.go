package main

import (
	"crypto/md5"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// 资源指纹服务：/assets/hashes.json 给出 assets 目录全部文件的 md5。
// 客户端启动时先取这份清单（no-cache，很小），再用它判断资源要不要重新下载：
// 本地缓存（IndexedDB）里的 md5 与清单一致就直接用，不一致才 fetch。
// md5 按 (mtime, size) 增量缓存：文件没动过不重算，几百 MB 的资产目录首算一次后近乎零开销。

type hashCache struct {
	mu     sync.RWMutex
	root   string
	known  map[string]string // 相对路径 → md5
	stamps map[string]uint64 // 相对路径 → mtime 秒<<32|size（变了才重算）
}

func newHashCache(root string) *hashCache {
	return &hashCache{root: root, known: map[string]string{}, stamps: map[string]uint64{}}
}

func stamp(st os.FileInfo) uint64 {
	return uint64(st.ModTime().Unix())<<32 | uint64(st.Size())
}

func (h *hashCache) file(rel string) string {
	st, err := os.Stat(filepath.Join(h.root, filepath.FromSlash(rel)))
	if err != nil {
		return "" // 文件没了：清单里剔除（调用方空串表示不存在）
	}
	s := stamp(st)
	h.mu.RLock()
	md, ok := h.stamps[rel]
	h.mu.RUnlock()
	if ok && md == s {
		h.mu.RLock()
		v := h.known[rel]
		h.mu.RUnlock()
		return v
	}
	b, err := os.ReadFile(filepath.Join(h.root, filepath.FromSlash(rel)))
	if err != nil {
		return ""
	}
	sum := md5.Sum(b)
	v := hex.EncodeToString(sum[:])
	h.mu.Lock()
	h.known[rel], h.stamps[rel] = v, s
	h.mu.Unlock()
	return v
}

func (h *hashCache) all() map[string]string {
	out := map[string]string{}
	err := filepath.WalkDir(h.root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, rerr := filepath.Rel(h.root, p)
		if rerr != nil || strings.HasPrefix(rel, "client"+string(filepath.Separator)) {
			return nil
		}
		if v := h.file(filepath.ToSlash(rel)); v != "" {
			out[filepath.ToSlash(rel)] = v
		}
		return nil
	})
	_ = err
	return out
}

func (h *hashCache) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(h.all())
}
