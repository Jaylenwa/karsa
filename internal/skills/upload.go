package skills

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// DecompressSkill decompresses an archive and extracts it to the skills directory.
// skillName is used as the folder name under ~/.karsa/skills/
func DecompressSkill(data []byte, skillName string) error {
	userSkillsDir := GetUserSkillsDir()
	skillDir := filepath.Join(userSkillsDir, skillName)

	if err := os.MkdirAll(skillDir, 0755); err != nil {
		return fmt.Errorf("create skill dir: %w", err)
	}

	if isZip(data) {
		return decompressZipTo(data, skillDir)
	}
	if isTarGz(data) {
		return decompressTarGzTo(data, skillDir)
	}
	return errors.New("unsupported archive format (only .zip and .tar.gz supported)")
}

// isZip checks if data is a ZIP archive (magic bytes "PK")
func isZip(data []byte) bool {
	return len(data) >= 2 && data[0] == 0x50 && data[1] == 0x4B
}

// isTarGz checks if data is a gzipped tar archive (gzip magic bytes)
func isTarGz(data []byte) bool {
	return len(data) >= 2 && data[0] == 0x1f && data[1] == 0x8b
}

// decompressZipTo extracts a ZIP archive to the specified directory
func decompressZipTo(data []byte, destDir string) error {
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("create zip reader: %w", err)
	}

	for _, f := range reader.File {
		if f.FileInfo().IsDir() {
			continue
		}

		// Validate path - prevent path traversal
		if err := validateArchivePath(f.Name); err != nil {
			continue
		}

		// If file has a prefix (like "skill-name/"), strip it
		relativePath := stripSkillPrefix(f.Name)

		destPath := filepath.Join(destDir, relativePath)

		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			continue
		}

		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			continue
		}

		if err := os.WriteFile(destPath, content, 0644); err != nil {
			return fmt.Errorf("write file %s: %w", relativePath, err)
		}
	}

	return nil
}

// decompressTarGzTo extracts a gzipped tar archive to the specified directory
func decompressTarGzTo(data []byte, destDir string) error {
	br := bytes.NewReader(data)
	gzipReader, err := gzip.NewReader(br)
	if err != nil {
		return fmt.Errorf("create gzip reader: %w", err)
	}
	defer gzipReader.Close()

	tr := tar.NewReader(gzipReader)

	for {
		header, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}

		if header.FileInfo().IsDir() {
			continue
		}

		// Validate path - prevent path traversal
		if err := validateArchivePath(header.Name); err != nil {
			continue
		}

		// If file has a prefix (like "skill-name/"), strip it
		relativePath := stripSkillPrefix(header.Name)

		destPath := filepath.Join(destDir, relativePath)

		if err := os.MkdirAll(filepath.Dir(destPath), 0755); err != nil {
			continue
		}

		content := make([]byte, header.Size)
		if _, err := tr.Read(content); err != nil && err != io.EOF {
			continue
		}

		if err := os.WriteFile(destPath, content, 0644); err != nil {
			return fmt.Errorf("write file %s: %w", relativePath, err)
		}
	}

	return nil
}

// stripSkillPrefix removes the skill-name/ prefix from archive paths
func stripSkillPrefix(name string) string {
	parts := strings.SplitN(name, "/", 2)
	if len(parts) > 1 {
		return parts[1]
	}
	return name
}

// validateArchivePath prevents path traversal attacks
func validateArchivePath(name string) error {
	clean := filepath.Clean(name)
	if strings.HasPrefix(clean, "..") || strings.Contains(clean, "/../") {
		return errors.New("path traversal detected")
	}
	return nil
}

// ValidateSkillName validates a skill name
func ValidateSkillName(name string) error {
	if name == "" {
		return errors.New("skill name cannot be empty")
	}
	if len(name) > 100 {
		return errors.New("skill name too long")
	}
	// for _, c := range name {
	// 	if !((c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
	// 		c == '-' || c == '_') {
	// 		return errors.New("skill name contains invalid characters")
	// 	}
	// }
	return nil
}
