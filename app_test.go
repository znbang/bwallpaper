package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/nsgotest"
)

// TestMain gives the platform the main thread under nsgo test -target.
func TestMain(m *testing.M) { nsgotest.Main(m) }

func TestAppRefreshAndApply(t *testing.T) {
	const archiveJSON = `{
		"images": [
			{
				"startdate": "20261127",
				"url": "/th?id=OHR.Sample_1920x1080.jpg",
				"urlbase": "/th?id=OHR.Sample",
				"copyright": "Sample Photo (© Tester)",
				"copyrightlink": "https://www.bing.com/search?q=Sample",
				"title": "Sample Landscape"
			},
			{
				"startdate": "20261126",
				"url": "/th?id=OHR.Prev_1920x1080.jpg",
				"urlbase": "/th?id=OHR.Prev",
				"copyright": "Prev Photo (© Tester)",
				"copyrightlink": "https://www.bing.com/search?q=Prev",
				"title": "Previous Landscape"
			}
		]
	}`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/HPImageArchive.aspx"):
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, archiveJSON)
		default:
			_, _ = w.Write(appIconPNG)
		}
	}))
	defer srv.Close()

	var appliedPath, dataDir string
	client := NewBingClient(filepath.Join(t.TempDir(), "cache"))
	client.BaseURL = srv.URL
	client.HTTPClient = srv.Client()

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		dataDir = cx.DataDir()
		return newAppRoot(cx, client, func(p string) error {
			appliedPath = p
			return nil
		}, false)
	})

	app.Resize(900, 680)
	app.Press("role:button 重新整理")
	app.WaitFor("text:已載入：Sample Landscape（20261127）", 15*time.Second)
	app.Settle()

	app.Press("role:button 設為桌布")
	app.WaitFor("text:已套用桌布：Sample Landscape（20261127）", 15*time.Second)
	if appliedPath == "" {
		t.Fatal("expected wallpaper apply callback to receive local path")
	}

	app.Press("role:button 11/26")
	app.WaitFor("text:預覽：Previous Landscape（20261126）", 15*time.Second)

	app.Press("role:switch 每日自動更新")
	app.Settle()
	saved, err := LoadSettings(filepath.Join(dataDir, "settings.json"))
	if err != nil {
		t.Fatalf("LoadSettings after switch toggle failed: %v", err)
	}
	if saved.AutoDaily {
		t.Fatal("expected AutoDaily=false in settings.json after toggle")
	}

	// Verify persisted LaunchAtLogin is restored when a new controller starts.
	saved.LaunchAtLogin = true
	app2 := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		if err := SaveSettings(filepath.Join(cx.DataDir(), "settings.json"), saved); err != nil {
			t.Fatalf("SaveSettings failed: %v", err)
		}
		ctrl := newWallpaperController(cx, client, nil)
		if !ctrl.atLogin.Get() {
			t.Error("expected atLogin to restore true from settings.json")
		}
		return core.View{}
	})
	app2.Settle()
}

func TestAppDownloadErrorInPreview(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/HPImageArchive.aspx") {
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, `{"images":[{"startdate":"20261127","url":"/th?id=OHR.Fail_1920x1080.jpg","urlbase":"/th?id=OHR.Fail","title":"Info"}]}`)
			return
		}
		http.Error(w, "upstream failure", http.StatusBadGateway)
	}))
	defer srv.Close()

	client := NewBingClient(filepath.Join(t.TempDir(), "cache"))
	client.BaseURL = srv.URL
	client.HTTPClient = srv.Client()

	app := nsgotest.Start(t, func(cx *core.Scope) core.Node {
		return newAppRoot(cx, client, nil, false)
	})
	app.Resize(900, 680)
	app.Press("role:button 重新整理")
	app.WaitFor("text:下載桌布失敗：image download returned status 502", 15*time.Second)
}
