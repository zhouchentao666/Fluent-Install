package main

import (
	"archive/zip"
	"bytes"
	"compress/zlib"
	"encoding/binary"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// --- Helpers ---
func extractZip(data []byte, dest string) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	for _, f := range zr.File {
		path := filepath.Join(dest, f.Name)
		if !strings.HasPrefix(path, filepath.Clean(dest)+string(os.PathSeparator)) {
			continue // zip slip
		}
		if f.FileInfo().IsDir() {
			_ = os.MkdirAll(path, 0755)
			continue
		}
		_ = os.MkdirAll(filepath.Dir(path), 0755)
		rc, err := f.Open()
		if err != nil {
			continue
		}
		out, err := os.Create(path)
		if err != nil {
			rc.Close()
			continue
		}
		_, _ = io.Copy(out, rc)
		out.Close()
		rc.Close()
	}
	return nil
}

func findFiles(root, pattern string) []string {
	re := regexp.MustCompile(pattern)
	var out []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if re.MatchString(filepath.Base(path)) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

func findFilesCaseInsensitive(root, pattern string) []string {
	re := regexp.MustCompile("(?i)" + pattern)
	var out []string
	_ = filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return nil
		}
		if re.MatchString(filepath.Base(path)) {
			out = append(out, path)
		}
		return nil
	})
	return out
}

func parseDepotsFromLuaFiles(luaFiles []string) map[string]string {
	depots := make(map[string]string)
	re := regexp.MustCompile(`addappid\((\d+),\s*1,\s*"([^"]*)"\)`)
	for _, f := range luaFiles {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		for _, m := range re.FindAllStringSubmatch(string(data), -1) {
			depots[m[1]] = m[2]
		}
	}
	return depots
}

func parseKeyVDF(path string) map[string]string {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	depots := make(map[string]string)
	// Minimal VDF parser for "depots" -> { "<id>" { "DecryptionKey" "<key>" } }
	re := regexp.MustCompile(`"depots"\s*\{([\s\S]*?)\n\s*\}`)
	m := re.FindStringSubmatch(string(data))
	if m == nil {
		return nil
	}
	block := m[1]
	idRe := regexp.MustCompile(`"(\d+)"\s*\{[^}]*"DecryptionKey"\s*"([^"]+)"`)
	for _, mm := range idRe.FindAllStringSubmatch(block, -1) {
		depots[mm[1]] = mm[2]
	}
	return depots
}

func (ctx *unlockContext) convertSTFiles(root string) error {
	files := findFiles(root, `.st$`)
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		lua, err := convertSTToLua(data)
		if err != nil {
			ctx.logf("convertSTFiles %s error: %v", f, err)
			continue
		}
		outPath := strings.TrimSuffix(f, ".st") + ".lua"
		_ = os.WriteFile(outPath, []byte(lua), 0644)
	}
	return nil
}

func convertSTToLua(data []byte) (string, error) {
	if len(data) < 12 {
		return "", fmt.Errorf("file too short")
	}
	xorkey := binary.LittleEndian.Uint32(data[0:4])
	size := binary.LittleEndian.Uint32(data[4:8])
	// xorkeyverify := binary.LittleEndian.Uint32(data[8:12])
	xorkey ^= 0xFFFEA4C8
	xorkey &= 0xFF

	if int(size)+12 > len(data) {
		return "", fmt.Errorf("encrypted data larger than file")
	}
	enc := data[12 : 12+size]
	dec := make([]byte, len(enc))
	for i := range enc {
		dec[i] = enc[i] ^ byte(xorkey)
	}
	zr, err := zlib.NewReader(bytes.NewReader(dec))
	if err != nil {
		return "", err
	}
	decompressed, err := io.ReadAll(zr)
	zr.Close()
	if err != nil {
		return "", err
	}
	if len(decompressed) < 512 {
		return "", fmt.Errorf("decompressed data too short")
	}
	return string(decompressed[512:]), nil
}

func (ctx *unlockContext) downloadBytes(url string) ([]byte, error) {
	resp, err := ctx.client.Get(url)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", resp.StatusCode)
	}
	return io.ReadAll(resp.Body)
}

func atoi(s string) int {
	v, _ := strconv.Atoi(s)
	return v
}
