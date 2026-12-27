package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 互备：stplug-in 与 config\lua 互相补齐缺失的游戏 lua；监听文件不参与互备。
func TestSyncLuaDirsMutualCopy(t *testing.T) {
	root := t.TempDir()
	st := filepath.Join(root, "config", "stplug-in")
	lua := filepath.Join(root, "config", "lua")
	for _, d := range []string{st, lua} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(st, "100.lua"), []byte("addappid(100)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lua, "200.lua"), []byte("addappid(200)\n"), 0644); err != nil {
		t.Fatal(err)
	}
	// 监听文件不应被复制
	if err := os.WriteFile(filepath.Join(st, "9.lua"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(lua, "manifest.lua"), []byte("x"), 0644); err != nil {
		t.Fatal(err)
	}

	if n := syncLuaDirs(root); n != 2 {
		t.Fatalf("expected 2 copied, got %d", n)
	}
	if !fileExists(filepath.Join(lua, "100.lua")) {
		t.Fatal("100.lua not copied to lua dir")
	}
	if !fileExists(filepath.Join(st, "200.lua")) {
		t.Fatal("200.lua not copied to stplug-in")
	}
	if fileExists(filepath.Join(lua, "9.lua")) {
		t.Fatal("9.lua should not be synced")
	}
	if fileExists(filepath.Join(st, "manifest.lua")) {
		t.Fatal("manifest.lua should not be synced")
	}

	// 收敛：再跑一遍应当没有新的复制
	if n := syncLuaDirs(root); n != 0 {
		t.Fatalf("expected 0 copied on second run, got %d", n)
	}
}

// 冲突：同名文件保留修改时间较新的一份。
func TestCopyIfNewerNewerWins(t *testing.T) {
	root := t.TempDir()
	a := filepath.Join(root, "a.lua")
	b := filepath.Join(root, "b.lua")
	if err := os.WriteFile(a, []byte("new"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b, []byte("old"), 0644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(2 * time.Hour)
	if err := os.Chtimes(a, future, future); err != nil {
		t.Fatal(err)
	}
	if !copyIfNewer(a, b) {
		t.Fatal("expected copy a -> b")
	}
	data, _ := os.ReadFile(b)
	if string(data) != "new" {
		t.Fatalf("expected b updated to 'new', got %q", data)
	}
	// 复制后 b 与 a 内容/时间一致，反向不应再复制
	if copyIfNewer(b, a) {
		t.Fatal("expected no reverse copy after convergence")
	}

	// b 更新时（更晚的修改时间），a->b 方向不应覆盖
	if err := os.WriteFile(b, []byte("newest"), 0644); err != nil {
		t.Fatal(err)
	}
	evenLater := future.Add(2 * time.Hour)
	if err := os.Chtimes(b, evenLater, evenLater); err != nil {
		t.Fatal(err)
	}
	if copyIfNewer(a, b) {
		t.Fatal("older a must not overwrite newer b")
	}
	data, _ = os.ReadFile(b)
	if string(data) != "newest" {
		t.Fatalf("expected b kept 'newest', got %q", data)
	}
}

// 入库双写：mirrorLuaToDirs 把 lua 复制到其余游戏 lua 目录。
func TestMirrorLuaFileDualWrite(t *testing.T) {
	root := t.TempDir()
	st := filepath.Join(root, "config", "stplug-in")
	lua := filepath.Join(root, "config", "lua")
	for _, d := range []string{st, lua} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(st, "300.lua")
	if err := os.WriteFile(src, []byte("addappid(300)\n"), 0644); err != nil {
		t.Fatal(err)
	}

	mirrorLuaToDirs(root, src)
	if !fileExists(filepath.Join(lua, "300.lua")) {
		t.Fatal("300.lua not mirrored to lua dir")
	}

	// 源目录自身不应被重复写入，也不应影响其它文件
	data, err := os.ReadFile(src)
	if err != nil || string(data) != "addappid(300)\n" {
		t.Fatalf("source file changed unexpectedly: %q err=%v", data, err)
	}
}
