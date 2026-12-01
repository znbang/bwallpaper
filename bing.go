package main

import (
	"cmp"
	"context"
	"encoding/json/v2"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	defaultBaseURL  = "https://www.bing.com"
	maxArchiveCount = 8
)

// Resolution represents a Bing wallpaper download resolution preset.
type Resolution string

const (
	ResolutionFHD Resolution = "1920x1080"
	ResolutionUHD Resolution = "3840x2160"
)

// MarketOption describes a supported Bing regional market.
type MarketOption struct {
	Code  string
	Label string
}

// SupportedMarkets lists common Bing markets for daily wallpapers.
var SupportedMarkets = []MarketOption{
	{Code: "zh-TW", Label: "台灣 (zh-TW)"},
	{Code: "en-US", Label: "美國 (en-US)"},
	{Code: "ja-JP", Label: "日本 (ja-JP)"},
	{Code: "zh-CN", Label: "中國 (zh-CN)"},
	{Code: "en-GB", Label: "英國 (en-GB)"},
	{Code: "de-DE", Label: "德國 (de-DE)"},
}

// WallpaperImage holds metadata for a single Bing daily wallpaper.
type WallpaperImage struct {
	StartDate     string `json:"startdate"`
	FullStartDate string `json:"fullstartdate,omitempty"`
	EndDate       string `json:"enddate,omitempty"`
	URL           string `json:"url"`
	URLBase       string `json:"urlbase"`
	Copyright     string `json:"copyright"`
	CopyrightLink string `json:"copyrightlink"`
	Title         string `json:"title"`
	Market        string `json:"market,omitempty"`
}

type archiveResponse struct {
	Images []WallpaperImage `json:"images"`
}

// BingClient fetches Bing daily wallpaper metadata and downloads cached images.
type BingClient struct {
	BaseURL    string
	HTTPClient *http.Client
	CacheDir   string
}

// NewBingClient creates a BingClient storing cached wallpapers under cacheDir.
func NewBingClient(cacheDir string) *BingClient {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		DialContext: (&net.Dialer{
			Timeout:   5 * time.Second,
			KeepAlive: 30 * time.Second,
		}).DialContext,
		TLSHandshakeTimeout:   5 * time.Second,
		ResponseHeaderTimeout: 10 * time.Second,
		ForceAttemptHTTP2:     true,
	}
	return &BingClient{
		BaseURL: defaultBaseURL,
		HTTPClient: &http.Client{
			Timeout:   45 * time.Second,
			Transport: transport,
		},
		CacheDir: cacheDir,
	}
}

func (c *BingClient) baseURL() string {
	return strings.TrimRight(cmp.Or(c.BaseURL, defaultBaseURL), "/")
}

func (c *BingClient) httpClient() *http.Client {
	if c.HTTPClient != nil {
		return c.HTTPClient
	}
	return http.DefaultClient
}

// FetchArchive fetches up to count recent daily wallpapers for the given market.
func (c *BingClient) FetchArchive(ctx context.Context, market string, idx, count int) ([]WallpaperImage, error) {
	market = cmp.Or(market, "zh-TW")
	count = min(max(count, 1), maxArchiveCount)
	idx = max(idx, 0)

	q := url.Values{}
	q.Set("format", "js")
	q.Set("idx", strconv.Itoa(idx))
	q.Set("n", strconv.Itoa(count))
	q.Set("mkt", market)
	q.Set("uhd", "1")

	endpoint := c.baseURL() + "/HPImageArchive.aspx?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, fmt.Errorf("create archive request: %w", err)
	}
	req.Header.Set("User-Agent", "bwallpaper/0.1")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch archive: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("archive returned status %d", resp.StatusCode)
	}

	var parsed archiveResponse
	if err := json.UnmarshalRead(resp.Body, &parsed); err != nil {
		return nil, fmt.Errorf("decode archive json: %w", err)
	}

	for i := range parsed.Images {
		parsed.Images[i].Market = market
	}
	return parsed.Images, nil
}

// ImageURL builds the primary download URL for the wallpaper at the requested resolution.
func (c *BingClient) ImageURL(img WallpaperImage, res Resolution) string {
	if img.URLBase != "" {
		if cmp.Or(res, ResolutionFHD) == ResolutionUHD {
			return c.baseURL() + img.URLBase + "_UHD.jpg"
		}
		return c.baseURL() + img.URLBase + "_" + string(ResolutionFHD) + ".jpg"
	}
	if strings.HasPrefix(img.URL, "http://") || strings.HasPrefix(img.URL, "https://") {
		return img.URL
	}
	return c.baseURL() + img.URL
}

func (c *BingClient) candidateURLs(img WallpaperImage, res Resolution) []string {
	var candidates []string
	add := func(u string) {
		if u != "" && !slices.Contains(candidates, u) {
			candidates = append(candidates, u)
		}
	}

	if img.URLBase != "" {
		if cmp.Or(res, ResolutionFHD) == ResolutionUHD {
			add(c.baseURL() + img.URLBase + "_UHD.jpg")
			add(c.baseURL() + img.URLBase + "_" + string(ResolutionUHD) + ".jpg")
		}
		add(c.baseURL() + img.URLBase + "_" + string(ResolutionFHD) + ".jpg")
	}
	if img.URL != "" {
		if strings.HasPrefix(img.URL, "http://") || strings.HasPrefix(img.URL, "https://") {
			add(img.URL)
		} else {
			add(c.baseURL() + img.URL)
		}
	}
	return candidates
}

// CachePath returns the local file path where the wallpaper image is cached.
func (c *BingClient) CachePath(img WallpaperImage, res Resolution) string {
	market := sanitizeFilePart(cmp.Or(img.Market, "default"))
	date := sanitizeFilePart(cmp.Or(img.StartDate, "unknown"))
	resStr := sanitizeFilePart(string(cmp.Or(res, ResolutionFHD)))
	return filepath.Join(c.CacheDir, fmt.Sprintf("%s_%s_%s.jpg", date, market, resStr))
}

// EnsureDownloaded returns the local cached file path for img, downloading it if absent.
func (c *BingClient) EnsureDownloaded(ctx context.Context, img WallpaperImage, res Resolution) (string, error) {
	if c.CacheDir == "" {
		return "", fmt.Errorf("cache directory is empty")
	}
	targetPath := c.CachePath(img, res)
	if info, err := os.Stat(targetPath); err == nil && info.Size() > 0 {
		return targetPath, nil
	}

	if err := os.MkdirAll(c.CacheDir, 0o755); err != nil {
		return "", fmt.Errorf("create cache dir: %w", err)
	}

	candidates := c.candidateURLs(img, res)
	if len(candidates) == 0 {
		return "", fmt.Errorf("no image URL available")
	}

	var lastErr error
	for _, imgURL := range candidates {
		if err := c.downloadToFile(ctx, imgURL, targetPath); err == nil {
			return targetPath, nil
		} else {
			lastErr = err
		}
	}
	return "", lastErr
}

func (c *BingClient) downloadToFile(ctx context.Context, imgURL, targetPath string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, imgURL, nil)
	if err != nil {
		return fmt.Errorf("create image request: %w", err)
	}
	req.Header.Set("User-Agent", "bwallpaper/0.1")

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return fmt.Errorf("download image: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("image download returned status %d", resp.StatusCode)
	}

	tmpFile, err := os.CreateTemp(c.CacheDir, "dl-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp image file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		_ = tmpFile.Close()
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := io.Copy(tmpFile, resp.Body); err != nil {
		return fmt.Errorf("write temp image file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp image file: %w", err)
	}
	if err := os.Rename(tmpPath, targetPath); err != nil {
		return fmt.Errorf("finalize cached image: %w", err)
	}
	cleanup = false
	return nil
}

// ClearCache removes all cached .jpg files and returns the number of deleted files.
func (c *BingClient) ClearCache() (int, error) {
	entries, err := os.ReadDir(c.CacheDir)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil
		}
		return 0, fmt.Errorf("read cache dir: %w", err)
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".jpg") {
			continue
		}
		if err := os.Remove(filepath.Join(c.CacheDir, entry.Name())); err == nil {
			removed++
		}
	}
	return removed, nil
}

func sanitizeFilePart(s string) string {
	var b strings.Builder
	for _, r := range s {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' || r == '_' {
			b.WriteRune(r)
		} else {
			b.WriteByte('_')
		}
	}
	return b.String()
}
