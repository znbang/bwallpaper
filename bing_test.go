package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBingClientFetchAndDownload(t *testing.T) {
	const archiveJSON = `{
		"images": [
			{
				"startdate": "20261127",
				"url": "/th?id=OHR.Test_1920x1080.jpg",
				"urlbase": "/th?id=OHR.Test",
				"copyright": "Taipei 101 (© Test)",
				"copyrightlink": "https://www.bing.com/search?q=Taipei",
				"title": "Taipei Night"
			}
		]
	}`

	var uhdHits int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/HPImageArchive.aspx"):
			if got := r.URL.Query().Get("mkt"); got != "zh-TW" {
				t.Errorf("expected mkt=zh-TW, got %q", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprint(w, archiveJSON)
		case strings.Contains(r.URL.RawQuery, "_UHD.jpg"):
			uhdHits++
			_, _ = w.Write([]byte("fake-uhd-jpeg-bytes"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	cacheDir := filepath.Join(t.TempDir(), "cache")
	client := NewBingClient(cacheDir)
	client.BaseURL = srv.URL

	imgs, err := client.FetchArchive(t.Context(), "zh-TW", 0, 1)
	if err != nil {
		t.Fatalf("FetchArchive failed: %v", err)
	}
	if len(imgs) != 1 || imgs[0].Title != "Taipei Night" {
		t.Fatalf("unexpected images: %+v", imgs)
	}

	path1, err := client.EnsureDownloaded(t.Context(), imgs[0], ResolutionUHD)
	if err != nil {
		t.Fatalf("EnsureDownloaded failed: %v", err)
	}
	data, err := os.ReadFile(path1)
	if err != nil || string(data) != "fake-uhd-jpeg-bytes" {
		t.Fatalf("unexpected cached file content: %q, err=%v", string(data), err)
	}

	// Second call should hit local cache without hitting server again.
	path2, err := client.EnsureDownloaded(t.Context(), imgs[0], ResolutionUHD)
	if err != nil || path2 != path1 {
		t.Fatalf("expected cache hit %q, got %q (err=%v)", path1, path2, err)
	}
	if uhdHits != 1 {
		t.Fatalf("expected 1 download request, got %d", uhdHits)
	}

	removed, err := client.ClearCache()
	if err != nil || removed != 1 {
		t.Fatalf("ClearCache removed=%d err=%v, want 1", removed, err)
	}
}

func TestBingClientFallbackToFHD(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.RawQuery, "_1920x1080.jpg") {
			_, _ = w.Write([]byte("fake-fhd-fallback"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	client := NewBingClient(filepath.Join(t.TempDir(), "cache"))
	client.BaseURL = srv.URL
	client.HTTPClient = srv.Client()

	img := WallpaperImage{
		StartDate: "20261122",
		URLBase:   "/th?id=OHR.GreenIceberg_ROW6926688504",
		Market:    "zh-TW",
	}
	p, err := client.EnsureDownloaded(t.Context(), img, ResolutionUHD)
	if err != nil {
		t.Fatalf("EnsureDownloaded fallback failed: %v", err)
	}
	data, err := os.ReadFile(p)
	if err != nil || string(data) != "fake-fhd-fallback" {
		t.Fatalf("unexpected fallback content: %q, err=%v", string(data), err)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")

	def, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings missing file failed: %v", err)
	}
	if def.Market != "zh-TW" || def.Resolution != ResolutionUHD || !def.AutoDaily {
		t.Fatalf("unexpected default settings: %+v", def)
	}

	want := Settings{
		Market:          "ja-JP",
		Resolution:      ResolutionFHD,
		AutoDaily:       false,
		LaunchAtLogin:   true,
		LastAppliedDate: "20261127",
	}
	if err := SaveSettings(path, want); err != nil {
		t.Fatalf("SaveSettings failed: %v", err)
	}
	got, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("LoadSettings failed: %v", err)
	}
	if got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
}
