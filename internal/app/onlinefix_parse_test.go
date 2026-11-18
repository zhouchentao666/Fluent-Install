package app

import (
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/transform"
)

const searchFixture = `<!DOCTYPE html><html><head><meta charset="windows-1251"></head><body>
<div class="news-search">
  <div class="article">
    <h2 class="title"><a class="big-link" href="/online/1234-it-takes-two.html">It Takes Two</a></h2>
    <div class="preview-text"><a href="https://online-fix.me/files/progs/steam">Steam</a></div>
    <div class="edit">v1.2.0</div>
    <time datetime="2024-05-01T10:00:00">1 May 2024</time>
    <img data-src="/uploads/posts/2024-05/cover.jpg">
  </div>
  <div class="article">
    <h2 class="title"><a class="big-link" href="https://online-fix.me/online/9999-other.html">Other Game</a></h2>
  </div>
</div>
</body></html>`

const detailFixture = `<!DOCTYPE html><html><head><meta charset="windows-1251"></head><body>
<h1 id="news-title">It Takes Two</h1>
<div class="lightedited">v1.2.0</div>
<span itemprop="dateModified">2024-06-01</span>
<a href="https://online-fix.me/files/progs/steam">Steam</a>
<div itemprop="articleBody">
  <p>Intro text</p>
  <h2>Как запускать</h2>
  <p>Шаг 1<br>Шаг 2</p>
  <h2>Кооператив</h2>
  <p>Coop text</p>
</div>
<div class="quote"><a href="https://online-fix.me:2053/uploads/It%20Takes%20Two/">Download</a></div>
<div class="quote"><a href="https://online-fix.me:2053/torrents/It%20Takes%20Two/">Torrent</a></div>
</body></html>`

const dirFixture = `<!DOCTYPE html><html><head><meta charset="utf-8"></head><body><pre>
<a href="../">../</a>
<a href="Fix%20Repair.zip">Fix Repair.zip</a>  12-Jan-2024 10:00  1.2M
<a href="readme.txt">readme.txt</a>  13-Feb-2024 11:30  512
</pre></body></html>`

func mustWindows1251(t *testing.T, s string) []byte {
	t.Helper()
	out, _, err := transform.Bytes(charmap.Windows1251.NewEncoder(), []byte(s))
	if err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	return out
}

func TestParseOnlineFixSearchPage(t *testing.T) {
	doc := parseOnlineFixHTML([]byte(searchFixture))
	items := parseOnlineFixSearchPage(doc)
	if len(items) != 2 {
		t.Fatalf("expected 2 items, got %d", len(items))
	}
	first := items[0]
	if first.Title != "It Takes Two" || first.URL != onlineFixSiteRoot+"/online/1234-it-takes-two.html" {
		t.Fatalf("unexpected first item: %+v", first)
	}
	if first.VersionText != "v1.2.0" || first.Source != "Steam" || first.UpdatedText != "2024-05-01T10:00:00" {
		t.Fatalf("unexpected metadata: %+v", first)
	}
	if !strings.HasSuffix(first.Cover, "/uploads/posts/2024-05/cover.jpg") {
		t.Fatalf("unexpected cover: %s", first.Cover)
	}
	if items[1].URL != "https://online-fix.me/online/9999-other.html" {
		t.Fatalf("absolute URL was not preserved: %s", items[1].URL)
	}
}

func TestParseOnlineFixDetailPage(t *testing.T) {
	doc := parseOnlineFixHTML(mustWindows1251(t, detailFixture))
	detail, msg := parseOnlineFixDetailPage(doc, "https://online-fix.me/online/1234.html")
	if detail == nil {
		t.Fatalf("detail parse failed: %s", msg)
	}
	if detail.Title != "It Takes Two" || detail.VersionText != "v1.2.0" || detail.Source != "Steam" {
		t.Fatalf("unexpected detail: %+v", detail)
	}
	if detail.UploadsBaseURL != "https://online-fix.me:2053/uploads/It%20Takes%20Two/" {
		t.Fatalf("unexpected uploads base: %s", detail.UploadsBaseURL)
	}
	if detail.GameDirName != "It Takes Two" {
		t.Fatalf("unexpected dir name: %s", detail.GameDirName)
	}
	if !strings.Contains(detail.Instructions, "Как запускать") || !strings.Contains(detail.Instructions, "Шаг 2") {
		t.Fatalf("instructions not decoded/extracted: %q", detail.Instructions)
	}
	if strings.Contains(detail.Instructions, "Кооператив") {
		t.Fatalf("instructions leaked past the next heading: %q", detail.Instructions)
	}
}

func TestParseOnlineFixDirectory(t *testing.T) {
	doc := parseOnlineFixHTML([]byte(dirFixture))
	files := parseOnlineFixDirectory(doc, "https://online-fix.me:2053/uploads/Game/Fix%20Repair/")
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d: %+v", len(files), files)
	}
	if files[0].Name != "Fix Repair.zip" || files[0].SizeText != "1.2M" || files[0].DateText != "12-Jan-2024 10:00" {
		t.Fatalf("unexpected first file: %+v", files[0])
	}
	if files[0].URL != "https://online-fix.me:2053/uploads/Game/Fix%20Repair/Fix%20Repair.zip" {
		t.Fatalf("unexpected file URL: %s", files[0].URL)
	}
	if files[1].Name != "readme.txt" || files[1].SizeText != "512" {
		t.Fatalf("unexpected second file: %+v", files[1])
	}
}

func TestSanitizeOnlineFixName(t *testing.T) {
	cases := map[string]string{
		"It Takes Two":      "It Takes Two",
		`Bad:Name?<>|`:      "Bad_Name_",
		"  .Trailing.  ":    "Trailing",
		"":                  "unknown",
		"Multi\\Slash/Name": "Multi_Slash_Name",
		"Line\nBreak\tName": "Line_Break_Name",
	}
	for input, want := range cases {
		if got := sanitizeOnlineFixName(input); got != want {
			t.Errorf("sanitize(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestDirNameFromURL(t *testing.T) {
	got := dirNameFromURL("https://online-fix.me:2053/uploads/It%20Takes%20Two/")
	if got != "It Takes Two" {
		t.Fatalf("dirNameFromURL = %q", got)
	}
}
