package filehistory

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"strings"
)

func BackupDir(baseDir, chatID string) string {
	return filepath.Join(baseDir, "file-history", chatID)
}

func ObjectDir(baseDir, chatID string) string {
	return filepath.Join(BackupDir(baseDir, chatID), "objects")
}

func ObjectPath(baseDir, chatID, hash string) string {
	return filepath.Join(ObjectDir(baseDir, chatID), hash)
}

func HashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func EnsureObject(baseDir, chatID, srcPath, hash string) error {
	dstPath := ObjectPath(baseDir, chatID, hash)
	if _, err := os.Stat(dstPath); err == nil {
		return nil
	} else if !os.IsNotExist(err) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
		return err
	}
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()
	tmpPath := dstPath + ".tmp"
	dst, err := os.Create(tmpPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		os.Remove(tmpPath)
		return err
	}
	if err := dst.Close(); err != nil {
		os.Remove(tmpPath)
		return err
	}
	return os.Rename(tmpPath, dstPath)
}

func GarbageCollectObjects(baseDir, chatID string, state *State) (*GCResult, error) {
	objectsDir := ObjectDir(baseDir, chatID)
	referenced := make(map[string]struct{})
	if state != nil {
		for _, snap := range state.Snapshots {
			for _, entry := range snap.Files {
				if entry.BackupFileName != "" {
					referenced[entry.BackupFileName] = struct{}{}
				}
			}
			for _, entry := range snap.Baseline {
				if entry.BackupFileName != "" {
					referenced[entry.BackupFileName] = struct{}{}
				}
			}
		}
	}

	entries, err := os.ReadDir(objectsDir)
	if err != nil {
		if os.IsNotExist(err) {
			return &GCResult{Referenced: len(referenced)}, nil
		}
		return nil, err
	}

	result := &GCResult{Referenced: len(referenced)}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if strings.HasSuffix(name, ".tmp") {
			continue
		}
		if _, ok := referenced[name]; ok {
			continue
		}
		if err := os.Remove(filepath.Join(objectsDir, name)); err != nil && !os.IsNotExist(err) {
			return nil, err
		}
		result.Removed++
	}
	return result, nil
}
