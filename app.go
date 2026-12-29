// Command bwallpaper is an NSGo desktop Bing Wallpaper application.
package main

import (
	"cmp"
	"context"
	_ "embed"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/nsgo-dev/nsgo"
	"github.com/nsgo-dev/nsgo/core"
	"github.com/nsgo-dev/nsgo/desktop"
	"github.com/nsgo-dev/nsgo/ui"
)

//go:embed assets/Icon.png
var appIconPNG []byte

const dailyPollInterval = 30 * time.Minute

type wallpaperController struct {
	cx           *core.Scope
	ctx          context.Context
	client       *BingClient
	settingsPath string
	applyFunc    func(string) error

	settings  *core.Signal[Settings]
	images    [maxArchiveCount]WallpaperImage
	imageLen  *core.Signal[int]
	imagesRev *core.Signal[int]
	selected   *core.Signal[int]
	preview    *core.Signal[string]
	previewErr *core.Signal[string]
	loading    *core.Signal[bool]
	status    *core.Signal[string]
	atLogin   *core.Signal[bool]

	loadSeq uint64
	mu      sync.Mutex
}

func newWallpaperController(cx *core.Scope, client *BingClient, applyFunc func(string) error) *wallpaperController {
	dataDir := cx.DataDir()
	cacheDir := filepath.Join(dataDir, "cache")
	settingsPath := filepath.Join(dataDir, "settings.json")

	if client == nil {
		client = NewBingClient(cacheDir)
	} else if client.CacheDir == "" {
		client.CacheDir = cacheDir
	}
	if applyFunc == nil {
		applyFunc = SetDesktopWallpaper
	}

	loaded, err := LoadSettings(settingsPath)
	initialStatus := "準備就緒"
	if err != nil {
		initialStatus = fmt.Sprintf("讀取設定失敗，已使用預設值：%v", err)
	}

	appCtx, cancel := context.WithCancel(context.Background())
	cx.Cleanup(cancel)

	ctrl := &wallpaperController{
		cx:           cx,
		ctx:          appCtx,
		client:       client,
		settingsPath: settingsPath,
		applyFunc:    applyFunc,
		settings:     core.NewSignal(cx, loaded),
		imageLen:     core.NewSignal(cx, 0),
		imagesRev:    core.NewSignal(cx, 0),
		selected:     core.NewSignal(cx, 0),
		preview:      core.NewSignal(cx, ""),
		previewErr:   core.NewSignal(cx, ""),
		loading:      core.NewSignal(cx, false),
		status:       core.NewSignal(cx, initialStatus),
		atLogin:      core.NewSignal(cx, loaded.LaunchAtLogin),
	}

	if desktop.IsAvailable(cx) {
		desktop.LaunchAtLogin(cx, func(sysOn bool) {
			if loaded.LaunchAtLogin && !sysOn {
				// Re-register when executable path changed (e.g. dev rebuild or moved binary).
				desktop.SetLaunchAtLogin(cx, true)
				ctrl.atLogin.Set(true)
				return
			}
			ctrl.atLogin.Set(sysOn || loaded.LaunchAtLogin)
		})
	}
	return ctrl
}

func (c *wallpaperController) setImages(imgs []WallpaperImage) {
	n := min(len(imgs), maxArchiveCount)
	clear(c.images[:])
	copy(c.images[:n], imgs[:n])
	c.imageLen.Set(n)
	c.imagesRev.Update(func(v int) int { return v + 1 })
}

func (c *wallpaperController) imageAt(idx int) (WallpaperImage, bool) {
	_ = c.imagesRev.Get()
	n := c.imageLen.Get()
	if idx < 0 || idx >= n {
		return WallpaperImage{}, false
	}
	return c.images[idx], true
}

func (c *wallpaperController) saveSettings(s Settings) {
	c.settings.Set(s)
	if err := SaveSettings(c.settingsPath, s); err != nil {
		c.status.Set(fmt.Sprintf("儲存設定失敗：%v", err))
	}
}

func (c *wallpaperController) selectedImage() (WallpaperImage, bool) {
	return c.imageAt(c.selected.Get())
}

func (c *wallpaperController) refresh(autoApply bool) {
	s := c.settings.Get()
	c.loadSeq++
	seq := c.loadSeq
	c.loading.Set(true)
	c.previewErr.Set("")
	c.status.Set("正在取得每日桌布...")

	ctx := c.ctx
	go func() {
		imgs, err := c.client.FetchArchive(ctx, s.Market, 0, maxArchiveCount)
		if err != nil {
			c.cx.Post(func() {
				if seq != c.loadSeq {
					return
				}
				c.loading.Set(false)
				msg := fmt.Sprintf("取得桌布清單失敗：%v", err)
				c.preview.Set("")
				c.previewErr.Set(msg)
				c.status.Set("取得桌布清單失敗")
			})
			return
		}
		if len(imgs) == 0 {
			c.cx.Post(func() {
				if seq != c.loadSeq {
					return
				}
				c.loading.Set(false)
				c.preview.Set("")
				c.previewErr.Set("未回傳任何桌布資料")
				c.status.Set("未回傳任何桌布資料")
			})
			return
		}

		// Update metadata and history list immediately before downloading the full image.
		c.cx.Post(func() {
			if seq != c.loadSeq {
				return
			}
			c.setImages(imgs)
			c.selected.Set(0)
			c.status.Set("正在下載桌布...")
		})

		localPath, dlErr := c.client.EnsureDownloaded(ctx, imgs[0], s.Resolution)
		c.cx.Post(func() {
			if seq != c.loadSeq {
				return
			}
			c.loading.Set(false)
			if dlErr != nil {
				msg := fmt.Sprintf("下載桌布失敗：%v", dlErr)
				c.preview.Set("")
				c.previewErr.Set(msg)
				c.status.Set("下載桌布失敗")
				return
			}
			c.previewErr.Set("")
			c.preview.Set(localPath)

			latest := imgs[0]
			if autoApply && s.AutoDaily && s.LastAppliedDate != latest.StartDate {
				c.applyWallpaper(latest, localPath)
				return
			}
			c.status.Set(fmt.Sprintf("已載入：%s（%s）", statusLabel(latest), latest.StartDate))
		})
	}()
}

func (c *wallpaperController) selectIndex(idx int) {
	img, ok := c.imageAt(idx)
	if !ok {
		return
	}
	c.loadSeq++
	seq := c.loadSeq
	c.selected.Set(idx)
	res := c.settings.Get().Resolution

	c.loading.Set(true)
	c.previewErr.Set("")
	c.status.Set(fmt.Sprintf("正在載入 %s 桌布...", img.StartDate))
	ctx := c.ctx
	go func() {
		localPath, err := c.client.EnsureDownloaded(ctx, img, res)
		c.cx.Post(func() {
			if seq != c.loadSeq {
				return
			}
			c.loading.Set(false)
			if err != nil {
				msg := fmt.Sprintf("下載失敗：%v", err)
				c.preview.Set("")
				c.previewErr.Set(msg)
				c.status.Set("下載失敗")
				return
			}
			c.previewErr.Set("")
			c.preview.Set(localPath)
			c.status.Set(fmt.Sprintf("預覽：%s（%s）", statusLabel(img), img.StartDate))
		})
	}()
}

func (c *wallpaperController) applySelected() {
	img, ok := c.selectedImage()
	if !ok {
		c.status.Set("目前沒有可套用的桌布")
		return
	}
	res := c.settings.Get().Resolution
	c.loading.Set(true)
	c.previewErr.Set("")
	c.status.Set("正在套用桌布...")
	ctx := c.ctx
	go func() {
		localPath, err := c.client.EnsureDownloaded(ctx, img, res)
		c.cx.Post(func() {
			c.loading.Set(false)
			if err != nil {
				msg := fmt.Sprintf("下載桌布失敗：%v", err)
				c.preview.Set("")
				c.previewErr.Set(msg)
				c.status.Set("下載桌布失敗")
				return
			}
			c.previewErr.Set("")
			c.preview.Set(localPath)
			c.applyWallpaper(img, localPath)
		})
	}()
}

func (c *wallpaperController) applyWallpaper(img WallpaperImage, localPath string) {
	c.mu.Lock()
	err := c.applyFunc(localPath)
	c.mu.Unlock()
	if err != nil {
		c.status.Set(fmt.Sprintf("套用桌布失敗：%v", err))
		return
	}
	s := c.settings.Get()
	s.LastAppliedDate = img.StartDate
	c.saveSettings(s)
	c.status.Set(fmt.Sprintf("已套用桌布：%s（%s）", statusLabel(img), img.StartDate))
}

func (c *wallpaperController) setMarket(code string) {
	s := c.settings.Get()
	if s.Market == code {
		return
	}
	s.Market = code
	c.saveSettings(s)
	c.refresh(false)
}

func (c *wallpaperController) setResolution(res Resolution) {
	s := c.settings.Get()
	if s.Resolution == res {
		return
	}
	s.Resolution = res
	c.saveSettings(s)
	c.selectIndex(c.selected.Get())
}

func (c *wallpaperController) clearCache() {
	removed, err := c.client.ClearCache()
	if err != nil {
		c.status.Set(fmt.Sprintf("清除快取失敗：%v", err))
		return
	}
	c.preview.Set("")
	c.previewErr.Set("")
	c.status.Set(fmt.Sprintf("已清除 %d 個快取圖片", removed))
}

func (c *wallpaperController) startScheduler() {
	ctx := c.ctx
	go func() {
		ticker := time.NewTicker(dailyPollInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.cx.Post(func() {
					if c.settings.Get().AutoDaily {
						c.refresh(true)
					}
				})
			}
		}
	}()
}

func (c *wallpaperController) setupTray(onShow func()) {
	if !desktop.IsAvailable(c.cx) {
		return
	}
	desktop.SetShutdownMode(c.cx, core.ShutdownOnExplicit)

	desktop.NewTray(c.cx, desktop.TrayOptions{
		Icon:    appIconPNG,
		Tooltip: "bWallpaper",
		OnClick: onShow,
		Menu: func() []desktop.MenuItem {
			return []desktop.MenuItem{
				{
					Label:    "顯示主視窗",
					OnSelect: onShow,
				},
				{Separator: true},
				{
					Label: "結束",
					OnSelect: func() {
						desktop.RequestQuit(c.cx)
					},
				},
			}
		},
	})
}

// App is the desktop application entry point managing tray, window, and scheduler lifetimes.
func App(app *core.Scope) {
	ctrl := newWallpaperController(app, nil, nil)

	var mainWin *desktop.Window
	openMainWindow := func(hidden bool) {
		if mainWin != nil && !mainWin.Closed() {
			if !hidden {
				mainWin.Show()
				mainWin.Focus()
			}
			return
		}
		mainWin = desktop.OpenWindow(app, desktop.WindowOptions{
			Title:  "bWallpaper",
			Key:    "main",
			Width:  900,
			Height: 680,
			Hidden: hidden,
			Constraints: core.WindowConstraints{
				MinWidth:  780,
				MinHeight: 580,
			},
		}, func(cx *core.Scope) core.Node {
			return renderMainView(cx, ctrl)
		})
		if mainWin != nil {
			desktop.SetMainWindow(app, mainWin)
			mainWin.OnClosing(app, func(c *core.WindowClosing) {
				c.Cancel()
				mainWin.Hide()
			})
		}
	}

	showMainWindow := func() {
		openMainWindow(false)
	}

	ctrl.setupTray(showMainWindow)
	desktop.OnReopen(app, showMainWindow)

	openMainWindow(desktop.LaunchedAtLogin(app))
	ctrl.startScheduler()
	app.AfterFunc(10*time.Millisecond, func() {
		ctrl.refresh(true)
	})
}

func newAppRoot(cx *core.Scope, client *BingClient, applyFunc func(string) error, autoStart bool) core.Node {
	ctrl := newWallpaperController(cx, client, applyFunc)
	if autoStart {
		ctrl.startScheduler()
		cx.AfterFunc(10*time.Millisecond, func() {
			ctrl.refresh(true)
		})
	}
	return renderMainView(cx, ctrl)
}

func choiceButton(textFunc func() string, selected func() bool, onPress func()) core.Node {
	return core.Show{
		When: selected,
		Then: func(*core.Scope) core.Node {
			return ui.Button{
				TextFunc: textFunc,
				Size:     ui.SizeSmall,
				Variant:  ui.ButtonPrimary,
				OnPress:  onPress,
			}
		},
		Else: func(*core.Scope) core.Node {
			return ui.Button{
				TextFunc: textFunc,
				Size:     ui.SizeSmall,
				Variant:  ui.ButtonOutline,
				OnPress:  onPress,
			}
		},
	}
}

func renderMainView(cx *core.Scope, ctrl *wallpaperController) core.Node {

	colors := ui.ColorsOf(cx)

	marketButtons := make([]core.Node, 0, len(SupportedMarkets)+1)
	marketButtons = append(marketButtons, core.Text{
		Content: "地區：",
		Style:   core.Style{FontSize: 12, Color: colors.Muted()},
	})
	for _, m := range SupportedMarkets {
		market := m
		marketButtons = append(marketButtons, choiceButton(
			func() string { return market.Code },
			func() bool { return ctrl.settings.Get().Market == market.Code },
			func() { ctrl.setMarket(market.Code) },
		))
	}

	historyButtons := make([]core.Node, 0, maxArchiveCount)
	for i := range maxArchiveCount {
		idx := i
		historyButtons = append(historyButtons, core.Show{
			When: func() bool { return idx < ctrl.imageLen.Get() },
			Then: func(*core.Scope) core.Node {
				return choiceButton(
					func() string {
						if img, ok := ctrl.imageAt(idx); ok {
							return formatShortDate(img.StartDate)
						}
						return ""
					},
					func() bool { return ctrl.selected.Get() == idx },
					func() { ctrl.selectIndex(idx) },
				)
			},
		})
	}

	return core.View{
		Style: core.Style{
			FlexGrow:   1,
			FlexShrink: core.Shrink(1),
			Padding:    core.All(20),
			PaddingEnv: core.EnvAll(core.EnvSafeArea),
			Gap:        14,
			Background: colors.Background(),
		},
		Children: []core.Node{
			// Header toolbar
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					Wrap:           core.Wrap,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Gap:            12,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Gap: 2},
						Children: []core.Node{
							core.Text{
								Content: "bWallpaper",
								Style:   core.Style{FontSize: 22, FontWeight: core.FontWeightBold, Color: colors.Text()},
							},
							core.Text{
								ContentFunc: func() string {
									s := ctrl.settings.Get()
									return fmt.Sprintf("地區：%s · 解析度：%s", s.Market, s.Resolution)
								},
								Style: core.Style{FontSize: 12, Color: colors.Muted()},
							},
						},
					},
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 6},
						Children: []core.Node{
							ui.Button{
								TextFunc: func() string {
									if ctrl.settings.Get().Resolution == ResolutionUHD {
										return "4K UHD"
									}
									return "1080p"
								},
								Size:    ui.SizeSmall,
								Variant: ui.ButtonOutline,
								OnPress: func() {
									if ctrl.settings.Get().Resolution == ResolutionUHD {
										ctrl.setResolution(ResolutionFHD)
									} else {
										ctrl.setResolution(ResolutionUHD)
									}
								},
							},
							ui.Button{
								Text:      "重新整理",
								BusyLabel: "載入中...",
								Size:      ui.SizeSmall,
								Variant:   ui.ButtonPrimary,
								Busy:      func() bool { return ctrl.loading.Get() },
								OnPress:   func() { ctrl.refresh(false) },
							},
						},
					},
				},
			},

			// Market selector row
			core.View{
				Style:    core.Style{Direction: core.Row, Wrap: core.Wrap, AlignItems: core.AlignCenter, Gap: 6},
				Children: marketButtons,
			},

			// Main preview card
			core.View{
				Style: core.Style{
					FlexGrow:     1,
					FlexShrink:   core.Shrink(1),
					Background:   colors.Surface(),
					CornerRadius: 12,
					BorderWidth:  1,
					BorderColor:  colors.Border(),
					Padding:      core.All(14),
					Gap:          12,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{
							FlexGrow:       1,
							FlexShrink:     core.Shrink(1),
							MinHeight:      core.Pt(240),
							CornerRadius:   8,
							Background:     colors.Inset(),
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifyCenter,
							Overflow:       core.Hidden,
						},
						Children: []core.Node{
							core.Show{
								When: func() bool { return ctrl.preview.Get() != "" && ctrl.previewErr.Get() == "" },
								Then: func(*core.Scope) core.Node {
									return core.Image{
										SourceFunc: func() core.ImageSource {
											return core.Src(ctrl.preview.Get())
										},
										OnError: func(err error) {
											ctrl.preview.Set("")
											ctrl.previewErr.Set(fmt.Sprintf("圖片載入失敗：%v", err))
											ctrl.status.Set("圖片載入失敗")
										},
										Style: core.Style{
											Width:  core.Pct(100),
											Height: core.Pct(100),
										},
									}
								},
								Else: func(*core.Scope) core.Node {
									return core.Show{
										When: func() bool { return !ctrl.loading.Get() && ctrl.previewErr.Get() != "" },
										Then: func(*core.Scope) core.Node {
											return core.Text{
												ContentFunc: func() string { return ctrl.previewErr.Get() },
												Style:       core.Style{Color: colors.Danger(), FontSize: 13, MaxWidth: core.Pct(90), Padding: core.All(16)},
											}
										},
										Else: func(*core.Scope) core.Node {
											return core.Text{
												ContentFunc: func() string {
													if ctrl.loading.Get() {
														return "正在下載桌布..."
													}
													return "尚未載入桌布預覽"
												},
												Style: core.Style{Color: colors.Muted(), FontSize: 14},
											}
										},
									}
								},
							},
						},
					},

					// Metadata & action buttons
					core.View{
						Style: core.Style{
							Direction:      core.Row,
							Wrap:           core.Wrap,
							AlignItems:     core.AlignCenter,
							JustifyContent: core.JustifySpaceBetween,
							Gap:            12,
						},
						Children: []core.Node{
							core.View{
								Style: core.Style{FlexGrow: 1, FlexShrink: core.Shrink(1), Gap: 4},
								Children: []core.Node{
									core.Show{
										When: func() bool {
											img, ok := ctrl.selectedImage()
											return !ok || meaningfulTitle(img) != ""
										},
										Then: func(*core.Scope) core.Node {
											return core.Text{
												ContentFunc: func() string {
													if img, ok := ctrl.selectedImage(); ok {
														return meaningfulTitle(img)
													}
													return "每日一圖"
												},
												Style: core.Style{FontSize: 16, FontWeight: core.FontWeightSemibold, Color: colors.Text()},
											}
										},
									},
									core.Text{
										ContentFunc: func() string {
											if img, ok := ctrl.selectedImage(); ok {
												return img.Copyright
											}
											return ""
										},
										Style: core.Style{FontSize: 12, Color: colors.Muted()},
									},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									ui.Button{
										Text:     "開啟快取位置",
										Size:     ui.SizeSmall,
										Variant:  ui.ButtonOutline,
										Disabled: func() bool { return ctrl.preview.Get() == "" },
										OnPress: func() {
											if p := ctrl.preview.Get(); p != "" && desktop.IsAvailable(cx) {
												desktop.RevealFile(cx, p, nil)
											}
										},
									},
									ui.Button{
										Text:    "查看故事",
										Size:    ui.SizeSmall,
										Variant: ui.ButtonSecondary,
										Disabled: func() bool {
											img, ok := ctrl.selectedImage()
											return !ok || img.CopyrightLink == ""
										},
										OnPress: func() {
											if img, ok := ctrl.selectedImage(); ok && img.CopyrightLink != "" {
												cx.OpenURL(img.CopyrightLink, nil)
											}
										},
									},
									ui.Button{
										Text:     "設為桌布",
										Size:     ui.SizeSmall,
										Variant:  ui.ButtonPrimary,
										Disabled: func() bool { return ctrl.imageLen.Get() == 0 || ctrl.loading.Get() },
										OnPress:  func() { ctrl.applySelected() },
									},
								},
							},
						},
					},
				},
			},

			// Recent 8 days selector
			core.View{
				Style: core.Style{
					Direction:  core.Row,
					Wrap:       core.Wrap,
					AlignItems: core.AlignCenter,
					Gap:        8,
				},
				Children: append([]core.Node{
					core.Text{
						Content: "近期桌布：",
						Style:   core.Style{FontSize: 12, Color: colors.Muted()},
					},
				}, historyButtons...),
			},

			// Bottom settings & status bar
			core.View{
				Style: core.Style{
					Direction:      core.Row,
					Wrap:           core.Wrap,
					AlignItems:     core.AlignCenter,
					JustifyContent: core.JustifySpaceBetween,
					Padding:        core.Symmetric(8, 12),
					Background:     colors.Surface(),
					CornerRadius:   8,
					BorderWidth:    1,
					BorderColor:    colors.Border(),
					Gap:            12,
				},
				Children: []core.Node{
					core.View{
						Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 16},
						Children: []core.Node{
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									ui.Switch{
										Label:   "每日自動更新",
										Size:    ui.SizeSmall,
										Checked: func() bool { return ctrl.settings.Get().AutoDaily },
										OnChange: func(on bool) {
											s := ctrl.settings.Get()
											s.AutoDaily = on
											ctrl.saveSettings(s)
										},
									},
									core.Text{Content: "每日自動更新", Style: core.Style{FontSize: 12, Color: colors.Text()}},
								},
							},
							core.View{
								Style: core.Style{Direction: core.Row, AlignItems: core.AlignCenter, Gap: 8},
								Children: []core.Node{
									ui.Switch{
										Label:    "登入自動啟動",
										Size:     ui.SizeSmall,
										Disabled: func() bool { return !desktop.IsAvailable(cx) },
										Checked:  func() bool { return ctrl.atLogin.Get() },
										OnChange: func(on bool) {
											if desktop.IsAvailable(cx) {
												desktop.SetLaunchAtLogin(cx, on)
											}
											ctrl.atLogin.Set(on)
											s := ctrl.settings.Get()
											s.LaunchAtLogin = on
											ctrl.saveSettings(s)
										},
									},
									core.Text{Content: "登入自動啟動", Style: core.Style{FontSize: 12, Color: colors.Text()}},
								},
							},
							ui.Button{
								Text:    "清除快取",
								Size:    ui.SizeSmall,
								Variant: ui.ButtonGhost,
								OnPress: func() { ctrl.clearCache() },
							},
						},
					},
					core.Text{
						ContentFunc: func() string { return ctrl.status.Get() },
						Style:       core.Style{FontSize: 12, Color: colors.Muted()},
					},
				},
			},
		},
	}
}

func meaningfulTitle(img WallpaperImage) string {
	t := strings.TrimSpace(img.Title)
	if t == "" || strings.EqualFold(t, "Info") {
		return ""
	}
	return t
}

func statusLabel(img WallpaperImage) string {
	return cmp.Or(meaningfulTitle(img), img.StartDate)
}

func formatShortDate(s string) string {
	if len(s) == 8 {
		return s[4:6] + "/" + s[6:8]
	}
	return s
}

func main() {
	nsgo.Run(App, nsgo.InstanceKey("dev.nsgo.bwallpaper"))
}
