package app

import (
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// buildTestTickets 构造一份与提取 worker 输出格式一致的 tickets.txt 内容。
func buildTestTickets(appid uint32, steamID uint64) (string, []byte, []byte) {
	appTicket := make([]byte, 128)
	binary.LittleEndian.PutUint64(appTicket[8:], steamID)
	binary.LittleEndian.PutUint32(appTicket[16:], appid)
	eticket := make([]byte, 64)
	for i := range eticket {
		eticket[i] = byte(i + 1)
	}
	content := fmt.Sprintf(
		"appid:%d\nappticket(%dbytes):%s\neticket(%dbytes):%s\n",
		appid, len(appTicket), hex.EncodeToString(appTicket),
		len(eticket), hex.EncodeToString(eticket),
	)
	return content, appTicket, eticket
}

func TestParseDenuvoTicketsFile(t *testing.T) {
	const appid = uint32(2054970)
	const steamID = uint64(76561198000000000)

	content, wantApp, wantE := buildTestTickets(appid, steamID)
	path := filepath.Join(t.TempDir(), "tickets.txt")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write tickets: %v", err)
	}

	parsed, err := parseDenuvoTicketsFile(path)
	if err != nil {
		t.Fatalf("parse tickets: %v", err)
	}
	if parsed.AppID != int64(appid) {
		t.Fatalf("appid = %d, want %d", parsed.AppID, appid)
	}
	if parsed.SteamID != steamID {
		t.Fatalf("steamid = %d, want %d", parsed.SteamID, steamID)
	}
	if string(parsed.AppTicket) != string(wantApp) {
		t.Fatalf("appticket mismatch")
	}
	if string(parsed.ETicket) != string(wantE) {
		t.Fatalf("eticket mismatch")
	}
}

func TestParseDenuvoTicketsFileAppIDMismatch(t *testing.T) {
	content, _, _ := buildTestTickets(2054970, 76561198000000000)
	path := filepath.Join(t.TempDir(), "tickets.txt")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write tickets: %v", err)
	}

	// 篡改声明 appid：票据内不含该 AppID，必须拒绝导入。
	bad := strings.Replace(content, "appid:2054970", "appid:123456", 1)
	if err := os.WriteFile(path, []byte(bad), 0644); err != nil {
		t.Fatalf("write tickets: %v", err)
	}

	if _, err := parseDenuvoTicketsFile(path); err == nil {
		t.Fatal("expected appid mismatch error, got nil")
	} else if pe, ok := err.(*denuvoParseError); !ok || pe.Code != "appid_not_embedded" {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRemoveDenuvoLegacyTicketLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "2054970.lua")
	content := strings.Join([]string{
		`addappid(2054970)`,
		`setAppTicket(2054970, "AABB")`,
		`setETicket(2054970, "CCDD")`,
		`setAppTicket(123456, "EEFF")`,
		`-- setAppTicket(2054970, "OLD")`,
		"",
	}, "\r\n")
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("write lua: %v", err)
	}

	if err := removeDenuvoLegacyTicketLines(path, 2054970); err != nil {
		t.Fatalf("remove legacy: %v", err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read lua: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, `setAppTicket(2054970, "AABB")`) ||
		strings.Contains(text, `setETicket(2054970, "CCDD")`) {
		t.Fatalf("target legacy lines not removed:\n%s", text)
	}
	if !strings.Contains(text, `-- setAppTicket(2054970, "OLD")`) {
		t.Fatalf("commented line was removed:\n%s", text)
	}
	if !strings.Contains(text, `addappid(2054970)`) {
		t.Fatalf("addappid line was removed:\n%s", text)
	}
	if !strings.Contains(text, `setAppTicket(123456, "EEFF")`) {
		t.Fatalf("unrelated appid line was removed:\n%s", text)
	}
}
