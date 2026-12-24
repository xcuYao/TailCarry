package main

import (
	"context"
	_ "embed"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"tailcarry/internal/clipboard"
	"tailcarry/internal/config"
	"tailcarry/internal/events"
	"tailcarry/internal/peerapi"
	"tailcarry/internal/sender"
	"tailcarry/internal/tsclient"
	"tailcarry/internal/updater"
)

//go:embed icon.png
var appIconLightPNG []byte

//go:embed icon-dark.png
var appIconDarkPNG []byte

//go:embed icon-dock.png
var appDockIconPNG []byte

//go:embed icon-tray.png
var trayIconLightPNG []byte

//go:embed icon-tray-dark.png
var trayIconDarkPNG []byte

var version = "0.13.2"

const (
	paneClipboard = "clipboard"
	paneFiles     = "files"
	paneTools     = "tools"
	paneSettings  = "settings"
)

// Brand palette for TailCarry:
// warm taupe brown (#A6896F / #8B6D54), coral red (#E85D4A), warm cream (#FAF7F2).
type brandPalette struct {
	primary     ui.Color // main accent (send button, out bubbles, active borders)
	primaryDark ui.Color // hover/pressed accent
	primaryText ui.Color // text/icon on primary
	soft        ui.Color // subtle warm tint for active peer / hover
	coral       ui.Color // unread badge & danger accent
	sidebarBg   ui.Color
	mainBg      ui.Color
	cardBg      ui.Color
	border      ui.Color
	text        ui.Color
	muted       ui.Color
	ok          ui.Color // ready / P2P / low-latency semantic green
	warn        ui.Color // online-without-app / DERP / medium-latency amber
	offline     ui.Color // offline / muted slate
}

func paletteFor(dark bool) brandPalette {
	if dark {
		return brandPalette{
			primary:     ui.Hex("#0A84FF"),
			primaryDark: ui.Hex("#409CFF"),
			primaryText: ui.Hex("#FFFFFF"),
			soft:        ui.Hex("#2C2C2E"),
			coral:       ui.Hex("#FF453A"),
			sidebarBg:   ui.Hex("#1C1C1E"),
			mainBg:      ui.Hex("#141416"),
			cardBg:      ui.Hex("#1F1F22"),
			border:      ui.Hex("#2C2C2E"),
			text:        ui.Hex("#F5F5F7"),
			muted:       ui.Hex("#8E8E93"),
			ok:          ui.Hex("#30D158"),
			warn:        ui.Hex("#FF9F0A"),
			offline:     ui.Hex("#636366"),
		}
	}
	return brandPalette{
		primary:     ui.Hex("#007AFF"),
		primaryDark: ui.Hex("#0062CC"),
		primaryText: ui.Hex("#FFFFFF"),
		soft:        ui.Hex("#E8E8ED"),
		coral:       ui.Hex("#FF3B30"),
		sidebarBg:   ui.Hex("#F5F5F7"),
		mainBg:      ui.Hex("#FFFFFF"),
		cardBg:      ui.Hex("#F9F9FB"),
		border:      ui.Hex("#E5E5EA"),
		text:        ui.Hex("#1D1D1F"),
		muted:       ui.Hex("#86868B"),
		ok:          ui.Hex("#34C759"),
		warn:        ui.Hex("#FF9500"),
		offline:     ui.Hex("#AEAEB2"),
	}
}

type peerItem struct {
	tsclient.Peer
	Ready bool
}

type pingState struct {
	Loading  bool
	Done     bool
	Latency  time.Duration
	Direct   bool
	Relay    string
	Endpoint string
	Err      string
}

type localFileSrv struct {
	srv *http.Server
	dir string
}

type transferState struct {
	ID       string
	Peer     string
	FileName string
	Sent     int64
	Total    int64
}

type desktopApp struct {
	inbox   string
	port    int
	allow   string
	maxSize int64

	ts        tsclient.Client
	peerSrv   *peerapi.Server
	store     *peerapi.Store
	evLog     *events.Log
	clipSync  *clipboard.Syncer
	stopWatch context.CancelFunc
	snd       *sender.Client
	ctx       context.Context
	cancel    context.CancelFunc

	// UI state (main thread only)
	win              *mygo.Window
	tray             *mygo.Tray
	logoLightBitmap  *ui.Bitmap
	logoDarkBitmap   *ui.Bitmap
	themeInit        bool
	isDark           bool
	showTray         bool
	showTrayCustom   *bool
	customInbox      bool
	quitting         bool
	activePane       string
	toolsTab         int
	detailPeer       string
	detailLoading    bool
	peerDetails      map[string]tsclient.PeerDetail
	sshUsers         map[string]string
	netcheckRunning  bool
	netcheckErr      string
	netcheckReport   *tsclient.NetcheckReport
	globe            globeState
	serveBusy         bool
	serveUseHTTPS     bool
	confirmServeReset bool
	serveErr          string
	serveTarget      string
	servePort        string
	serveEntries      []tsclient.ServeEntry
	localServeMu      sync.Mutex
	localServers      map[string]localFileSrv
	exitNodes         []tsclient.ExitNode
	exitBusy          bool
	exitErr           string
	exitAllowLAN      bool
	dnsStatus         *tsclient.DNSStatus
	dnsBusy           bool
	dnsErr            string
	dnsQueryDomain    string
	dnsQuerying       bool
	dnsQueryResult    *tsclient.DNSQueryResult
	self             tsclient.Peer
	tsErr            string
	peers            []peerItem
	pingResults      map[string]pingState
	pingingAll       bool
	selected         string
	history          []events.Event
	unreadFiles      int
	filesFilter      string
	transfers        []*transferState
	statusText       string
	sending          bool
	refreshing       bool
	checkingUpdate   bool
	updating         bool
	updateProgress   float64
	availableUpdate  *updater.Release
	clipCfg          config.ClipboardConfig
	clipHistory      []clipboard.HistoryEntry
	clipFilter       string
	clipSearch       string
	clipThumbs       map[string]*ui.Bitmap
	clipPushing      bool
}

func legacyInbox() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "tsdrop-inbox"
	}
	if runtime.GOOS == "linux" {
		return filepath.Join(home, "tsdrop-inbox")
	}
	return filepath.Join(home, "Downloads", "tsdrop")
}

func defaultInbox() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return "tailcarry-inbox"
	}
	if runtime.GOOS == "linux" {
		return filepath.Join(home, "tailcarry-inbox")
	}
	return filepath.Join(home, "Downloads", "TailCarry")
}

// resolveInitialInbox preserves an existing legacy tsdrop inbox so existing
// users do not lose files or chat history when upgrading to TailCarry.
func resolveInitialInbox() string {
	newDir := defaultInbox()
	if _, err := os.Stat(newDir); err == nil {
		return newDir
	}
	oldDir := legacyInbox()
	if st, err := os.Stat(oldDir); err == nil && st.IsDir() {
		return oldDir
	}
	return newDir
}

func main() {
	initDesktopLog()
	updater.CleanupOld()
	inboxFlag := flag.String("inbox", "", "directory to save received files and messages")
	portFlag := flag.Int("port", peerapi.DefaultPort, "TCP port to listen on Tailscale IPs")
	allowFlag := flag.String("allow", "", "comma-separated allowlist of peer names, tags, logins, or IPs")
	flag.Parse()

	mygo.App.SetName("TailCarry")
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	savedCfg, _ := config.Load()
	chosenInbox := *inboxFlag
	customInbox := false
	if chosenInbox == "" {
		if savedCfg.Inbox != "" {
			chosenInbox = savedCfg.Inbox
			customInbox = true
		} else {
			chosenInbox = resolveInitialInbox()
		}
	}
	sshUsers := savedCfg.SSHUsers
	if sshUsers == nil {
		sshUsers = map[string]string{}
	}
	absInbox, err := filepath.Abs(chosenInbox)
	if err != nil {
		log.Fatal(err)
	}
	st, err := peerapi.NewStore(absInbox, 20<<30)
	if err != nil {
		log.Fatalf("init inbox %s: %v", absInbox, err)
	}
	evLog, err := events.Open(absInbox)
	if err != nil {
		log.Fatalf("init event log: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	logoLightBmp, _ := ui.DecodeBitmapScaled(appIconLightPNG, 64)
	logoDarkBmp, _ := ui.DecodeBitmapScaled(appIconDarkPNG, 64)
	app := &desktopApp{
		inbox:            absInbox,
		port:             *portFlag,
		allow:            *allowFlag,
		maxSize:          20 << 30,
		store:            st,
		evLog:            evLog,
		snd:              sender.New(*portFlag),
		ctx:              ctx,
		cancel:           cancel,
		logoLightBitmap:  logoLightBmp,
		logoDarkBitmap:   logoDarkBmp,
		showTray:        savedCfg.EffectiveShowTray(runtime.GOOS),
		showTrayCustom:  savedCfg.ShowTray,
		clipCfg:         savedCfg.Clipboard,
		clipThumbs:      map[string]*ui.Bitmap{},
		customInbox:     customInbox,
		activePane:      paneClipboard,
		peerDetails:     map[string]tsclient.PeerDetail{},
		sshUsers:        sshUsers,
		localServers:    map[string]localFileSrv{},
		exitAllowLAN:    true,
		globe:           newGlobeState(),
		pingResults:     map[string]pingState{},
		statusText:      "正在连接本机 Tailscale…",
	}

	if items, err := evLog.Recent("", 300); err == nil {
		app.history = items
	}

	ts, err := tsclient.NewCLI()
	if err != nil {
		app.tsErr = err.Error()
		app.statusText = "未找到 Tailscale：" + err.Error()
	} else {
		app.ts = ts
		app.clipSync = clipboard.NewSyncer(clipboard.Options{
			TS:     ts,
			Pusher: app.snd,
			Config: savedCfg.Clipboard,
			OnEvent: func(ev clipboard.SyncEvent) {
				mygo.RunOnMain(func() {
					app.onClipboardEvent(ev)
				})
			},
		})
		app.peerSrv = &peerapi.Server{
			TS:        ts,
			Store:     st,
			Events:    evLog,
			Clipboard: app.clipSync,
			Allow:     peerapi.ParseAllowList(*allowFlag),
			Version:   version,
		}
		go func() {
			_ = app.peerSrv.ListenAndServe(ctx, *portFlag)
		}()
	}

	mygo.App.OnSecondInstance(func(_ []string, _ string) {
		app.showWindow()
	})
	mygo.App.OnActivate(func(hasVisibleWindows bool) {
		if !hasVisibleWindows {
			app.showWindow()
		}
	})
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) {
		app.quitting = true
		app.stopAllLocalFileServers()
		cancel()
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		app.destroyTray()
	})
	mygo.App.WhenReady(app.onReady)

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func (a *desktopApp) currentAppIconPNG() []byte {
	if a.isDark && len(appIconDarkPNG) > 0 {
		return appIconDarkPNG
	}
	return appIconLightPNG
}

func (a *desktopApp) logoBitmapFor(dark bool) *ui.Bitmap {
	if dark && a.logoDarkBitmap != nil {
		return a.logoDarkBitmap
	}
	return a.logoLightBitmap
}

func (a *desktopApp) syncAppearance(dark bool) {
	if a.themeInit && a.isDark == dark {
		return
	}
	a.themeInit = true
	a.isDark = dark
	_ = mygo.App.Dock.SetIcon(appDockIconPNG)
}

func (a *desktopApp) onReady() {
	_ = mygo.App.Dock.SetIcon(appDockIconPNG)
	a.win = mygo.NewWindow(mygo.WindowOptions{
		Title:     "TailCarry",
		Width:     960,
		Height:    660,
		MinWidth:  720,
		MinHeight: 480,
		Content:   ui.View(a.view),
	})
	a.win.Center()

	a.win.OnClose(func(e *mygo.CloseEvent) {
		if !a.quitting {
			e.PreventDefault()
			a.win.Hide()
		}
	})

	if a.showTray {
		a.setupTray()
	}
	if a.clipSync != nil {
		a.clipSync.Start(a.ctx)
	}
	a.startEventWatcher()
	go a.periodicRefresh()
	go func() {
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(3 * time.Second):
			a.checkUpdateAsync(true)
		}
	}()
}

func (a *desktopApp) setupTray() {
	if a.tray != nil {
		return
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIconLightPNG,
		IconIsTemplate: false,
		ToolTip:        "TailCarry — Tailscale 文件与消息互传",
	})
	if err != nil {
		log.Printf("tray unavailable: %v", err)
		return
	}
	a.tray = tray
	applyTrayIcon := func() {
		if tray.Dark() {
			_ = tray.SetIcon(trayIconDarkPNG, false)
		} else {
			_ = tray.SetIcon(trayIconLightPNG, false)
		}
	}
	applyTrayIcon()
	tray.OnAppearanceChange(applyTrayIcon)

	menu := mygo.NewMenu([]*mygo.MenuItem{
		{Label: "显示 TailCarry 窗口", Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() }},
		{Label: "剪贴板历史", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneClipboard
			a.showWindow()
			a.invalidate()
		}},
		{Label: "推送剪贴板到其他设备", Click: func(*mygo.MenuItem, *mygo.Window) { a.pushClipboardAsync() }},
		mygo.Separator(),
		{Label: "传文件", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneFiles
			a.unreadFiles = 0
			a.showWindow()
			a.invalidate()
		}},
		{Label: "打开收件箱", Click: func(*mygo.MenuItem, *mygo.Window) { _ = mygo.Shell.OpenPath(a.inbox) }},
		{Label: "设备与工具", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneTools
			a.showWindow()
			a.invalidate()
		}},
		{Label: "设置", Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneSettings
			a.showWindow()
			a.invalidate()
		}},
		{Label: "检查更新", Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow(); a.checkUpdateAsync(false) }},
		mygo.Separator(),
		{Label: "退出 TailCarry", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})

	if runtime.GOOS == "linux" {
		tray.SetMenu(menu)
	} else {
		tray.OnClick(func() {
			if a.win.IsVisible() {
				a.win.Hide()
			} else {
				a.showWindow()
			}
		})
		tray.OnRightClick(func() {
			tray.SetMenu(menu)
			defer tray.SetMenu(nil)
			tray.PopUpMenu()
		})
	}
}

func (a *desktopApp) destroyTray() {
	if a.tray != nil {
		a.tray.Destroy()
		a.tray = nil
	}
}

func (a *desktopApp) saveConfig() error {
	cfg := config.Config{
		SSHUsers:  a.sshUsers,
		ShowTray:  a.showTrayCustom,
		Clipboard: a.clipCfg,
	}
	if a.customInbox {
		cfg.Inbox = a.inbox
	}
	return config.Save(cfg)
}

func (a *desktopApp) setShowTray(on bool) {
	a.showTray = on
	v := on
	a.showTrayCustom = &v
	if on {
		a.setupTray()
		a.statusText = "已在状态栏显示 TailCarry 图标"
	} else {
		a.destroyTray()
		a.statusText = "已隐藏状态栏图标（点击程序坞图标可随时唤出窗口）"
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = "保存配置失败：" + err.Error()
	}
	a.invalidate()
}

func (a *desktopApp) showWindow() {
	if a.win == nil {
		return
	}
	a.win.Show()
	a.win.Focus()
}

func (a *desktopApp) startEventWatcher() {
	if a.stopWatch != nil {
		a.stopWatch()
	}
	wctx, wcancel := context.WithCancel(a.ctx)
	a.stopWatch = wcancel
	evLog := a.evLog
	go func() {
		ch, unsub := evLog.Subscribe()
		defer unsub()
		for {
			select {
			case <-wctx.Done():
				return
			case ev, ok := <-ch:
				if !ok {
					return
				}
				mygo.RunOnMain(func() {
					a.onEvent(ev)
				})
			}
		}
	}()
}

func (a *desktopApp) onEvent(ev events.Event) {
	for _, x := range a.history {
		if x.ID == ev.ID {
			return
		}
	}
	a.history = append(a.history, ev)
	if len(a.history) > 500 {
		a.history = a.history[len(a.history)-500:]
	}
	if ev.Dir == events.In && ev.Kind == events.KindFile {
		if a.activePane != paneFiles || !a.win.IsVisible() {
			a.unreadFiles++
		}
		summary := fmt.Sprintf("收到文件：%s (%s)", ev.SavedAs, fmtBytes(ev.Size))
		a.statusText = fmt.Sprintf("来自 %s：%s", ev.Peer, singleLineSummary(summary, 60))
		n := mygo.NewNotification(mygo.NotificationOptions{
			Title: "TailCarry · " + ev.Peer,
			Body:  summary,
			Image: a.currentAppIconPNG(),
		})
		n.OnClick(func() {
			mygo.RunOnMain(func() {
				a.activePane = paneFiles
				a.unreadFiles = 0
				a.showWindow()
				a.win.Invalidate()
			})
		})
		_ = n.Show()
	}
	a.invalidate()
}

func (a *desktopApp) periodicRefresh() {
	a.refreshPeersAsync()
	ticker := time.NewTicker(25 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-a.ctx.Done():
			return
		case <-ticker.C:
			a.refreshPeersAsync()
		}
	}
}

func (a *desktopApp) refreshPeersAsync() {
	if a.ts == nil {
		return
	}
	mygo.RunOnMain(func() {
		a.refreshing = true
		a.invalidate()
	})
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
		defer cancel()
		self, err := a.ts.Self(ctx)
		if err != nil {
			mygo.RunOnMain(func() {
				a.refreshing = false
				a.tsErr = err.Error()
				a.statusText = "Tailscale 未就绪：" + err.Error()
				a.invalidate()
			})
			return
		}
		peers, err := a.ts.Peers(ctx)
		if err != nil {
			mygo.RunOnMain(func() {
				a.refreshing = false
				a.tsErr = err.Error()
				a.statusText = "获取设备失败：" + err.Error()
				a.invalidate()
			})
			return
		}

		items := make([]peerItem, len(peers))
		var wg sync.WaitGroup
		for i, p := range peers {
			items[i] = peerItem{Peer: p}
			if !p.Online {
				continue
			}
			wg.Add(1)
			go func(idx int, peer tsclient.Peer) {
				defer wg.Done()
				if _, err := a.snd.Probe(ctx, peer); err == nil {
					items[idx].Ready = true
				}
			}(i, p)
		}
		wg.Wait()

		sort.Slice(items, func(i, j int) bool {
			if items[i].Ready != items[j].Ready {
				return items[i].Ready
			}
			if items[i].Online != items[j].Online {
				return items[i].Online
			}
			return items[i].Name < items[j].Name
		})

		mygo.RunOnMain(func() {
			a.refreshing = false
			a.tsErr = ""
			a.self = self
			a.peers = items
			if a.selected == "" && len(items) > 0 {
				a.selected = items[0].Name
			}
			if strings.HasPrefix(a.statusText, "正在连接") || strings.HasPrefix(a.statusText, "Tailscale 未就绪") {
				a.statusText = "已就绪 · 监听端口 " + fmt.Sprint(a.port)
			}
			a.invalidate()
		})
	}()
}

func (a *desktopApp) selectedPeer() (peerItem, bool) {
	for _, p := range a.peers {
		if p.Name == a.selected {
			return p, true
		}
	}
	return peerItem{}, false
}

func (a *desktopApp) checkUpdateAsync(silent bool) {
	if a.checkingUpdate || a.updating {
		return
	}
	mygo.RunOnMain(func() {
		a.checkingUpdate = true
		if !silent {
			a.statusText = "正在检查更新…"
		}
		a.invalidate()
	})
	go func() {
		rel, err := updater.Check(a.ctx, updater.DefaultRepo, version)
		mygo.RunOnMain(func() {
			a.checkingUpdate = false
			if err != nil {
				if !silent {
					a.statusText = "检查更新失败：" + err.Error()
				}
			} else if rel != nil {
				a.availableUpdate = rel
				a.statusText = fmt.Sprintf("发现新版本 %s，点击左上角按钮即可一键升级", rel.TagName)
			} else if !silent {
				a.statusText = fmt.Sprintf("当前已是最新版本 (v%s)", version)
			}
			a.invalidate()
		})
	}()
}

func (a *desktopApp) applyUpdateAsync() {
	rel := a.availableUpdate
	if rel == nil || a.updating {
		return
	}
	a.updating = true
	a.updateProgress = 0
	a.statusText = fmt.Sprintf("正在下载 %s…", rel.TagName)
	a.invalidate()

	go func() {
		err := updater.Apply(a.ctx, rel, func(done, total int64) {
			pct := 0.0
			if total > 0 {
				pct = float64(done) / float64(total)
			}
			mygo.RunOnMain(func() {
				a.updateProgress = pct
				a.statusText = fmt.Sprintf("正在下载 %s… %.0f%% (%s / %s)", rel.TagName, pct*100, fmtBytes(done), fmtBytes(total))
				a.invalidate()
			})
		})
		mygo.RunOnMain(func() {
			if err != nil {
				a.updating = false
				a.statusText = "更新失败：" + err.Error()
				a.invalidate()
				return
			}
			a.statusText = "更新完成，正在重启…"
			a.invalidate()
			mygo.App.Quit()
		})
	}()
}

func (a *desktopApp) pingOneAsync(p peerItem) {
	if a.ts == nil || !p.Online {
		return
	}
	ip, ok := p.PrimaryIP()
	if !ok {
		return
	}
	a.pingResults[p.Name] = pingState{Loading: true}
	a.statusText = fmt.Sprintf("正在测速 %s (%s)…", p.Name, ip)
	a.invalidate()

	go func(name string, targetIP tsclient.Peer) {
		addr, _ := targetIP.PrimaryIP()
		res, err := a.ts.Ping(a.ctx, addr)
		mygo.RunOnMain(func() {
			if err != nil {
				a.pingResults[name] = pingState{Done: true, Err: err.Error()}
				a.statusText = fmt.Sprintf("测速 %s 失败：%v", name, err)
			} else {
				a.pingResults[name] = pingState{
					Done:     true,
					Latency:  res.Latency,
					Direct:   res.Direct,
					Relay:    res.Relay,
					Endpoint: res.Endpoint,
				}
				a.statusText = fmt.Sprintf("%s 测速完成：%s", name, formatPingLong(a.pingResults[name]))
			}
			a.invalidate()
		})
	}(p.Name, p.Peer)
}

func (a *desktopApp) pingAllOnlineAsync() {
	if a.ts == nil || a.pingingAll {
		return
	}
	var targets []peerItem
	for _, p := range a.peers {
		if p.Online {
			targets = append(targets, p)
			a.pingResults[p.Name] = pingState{Loading: true}
		}
	}
	if len(targets) == 0 {
		a.statusText = "没有可测速的在线设备"
		a.invalidate()
		return
	}
	a.pingingAll = true
	a.statusText = fmt.Sprintf("正在并发测速 %d 台在线设备…", len(targets))
	a.invalidate()

	go func() {
		var wg sync.WaitGroup
		for _, t := range targets {
			t := t
			ip, ok := t.PrimaryIP()
			if !ok {
				continue
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				res, err := a.ts.Ping(a.ctx, ip)
				mygo.RunOnMain(func() {
					if err != nil {
						a.pingResults[t.Name] = pingState{Done: true, Err: err.Error()}
					} else {
						a.pingResults[t.Name] = pingState{
							Done:     true,
							Latency:  res.Latency,
							Direct:   res.Direct,
							Relay:    res.Relay,
							Endpoint: res.Endpoint,
						}
					}
					a.invalidate()
				})
			}()
		}
		wg.Wait()
		mygo.RunOnMain(func() {
			a.pingingAll = false
			a.statusText = fmt.Sprintf("已完成 %d 台在线设备测速", len(targets))
			a.invalidate()
		})
	}()
}

func (a *desktopApp) setSSHUser(peerName, user string) {
	if a.sshUsers == nil {
		a.sshUsers = map[string]string{}
	}
	user = strings.TrimSpace(user)
	if user == "" {
		delete(a.sshUsers, peerName)
	} else {
		a.sshUsers[peerName] = user
	}
	_ = a.saveConfig()
}

func (a *desktopApp) invalidate() {
	if a.win != nil {
		a.win.Invalidate()
	}
}

func (a *desktopApp) view(c *ui.Context) {
	if c.Shortcut(ui.Cmd, ui.KeyW) {
		a.win.Hide()
	}
	c.OnShortcut(ui.Cmd, ui.KeyQ, mygo.App.Quit)
	if c.Shortcut(ui.Cmd, ui.KeyR) {
		a.refreshPeersAsync()
	}

	dark := c.Theme().Dark
	a.syncAppearance(dark)
	pal := paletteFor(dark)

	ui.Row(c).Fill().Background(pal.mainBg).Children(func() {
		// Left navigation sidebar
		ui.Column(c).Width(218).FillHeight().Background(pal.sidebarBg).BorderEndWidth(1).BorderColor(pal.border).Children(func() {
			// Brand header
			ui.Row(c).Padding(16, 14, 12, 14).Gap(10).AlignItems(ui.Center).Children(func() {
				if bmp := a.logoBitmapFor(dark); bmp != nil {
					ui.Image(c, bmp).Width(34).Height(34).Radius(8)
				}
				ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(6).Children(func() {
						ui.Text(c, "TailCarry").FontSize(15).Bold().TextColor(pal.text)
						ui.Spacer(c)
						if a.availableUpdate != nil {
							updBtn := ui.Row(c.Key("upd-btn")).Padding(2, 7).Radius(10).Gap(3).AlignItems(ui.Center).Background(pal.coral)
							if updBtn.Hovered() && !a.updating {
								updBtn.Opacity(0.9)
							}
							if updBtn.Clicked() && !a.updating {
								a.applyUpdateAsync()
							}
							updBtn.Children(func() {
								ui.Icon(c, iconDownload).Width(10).Height(10).TextColor(ui.Hex("#ffffff"))
								lbl := "升级"
								if a.updating {
									lbl = fmt.Sprintf("%.0f%%", a.updateProgress*100)
								}
								ui.Text(c, lbl).FontSize(10).Bold().TextColor(ui.Hex("#ffffff"))
							})
						} else {
							verBtn := ui.Box(c.Key("ver-btn")).Padding(2, 6).Radius(6).Tooltip("点击检查更新")
							if verBtn.Hovered() && !a.checkingUpdate {
								verBtn.Background(pal.soft)
							}
							if verBtn.Clicked() && !a.checkingUpdate {
								a.checkUpdateAsync(false)
							}
							verBtn.Children(func() {
								lbl := "v" + version
								if a.checkingUpdate {
									lbl = "检查中…"
								}
								ui.Text(c, lbl).FontSize(10).TextColor(pal.muted)
							})
						}
					})
					selfLine := "正在连接 Tailscale…"
					if a.tsErr != "" {
						selfLine = "Tailscale 未就绪"
					} else if a.self.Name != "" {
						ip, _ := a.self.PrimaryIP()
						selfLine = fmt.Sprintf("%s · %s", a.self.Name, ip)
					}
					selfTxt := ui.Text(c.Key("self-line"), selfLine).FontSize(10).TextColor(pal.muted).SingleLine().MaxLines(1).Selectable()
					a.attachSelectCopyMenu(selfTxt, selfLine, nil)
				})
			})

			ui.Divider(c)

			// 4 Primary Navigation Items
			ui.Column(c).FillWidth().Padding(10, 10).Gap(4).Children(func() {
				a.renderNavItem(c, "nav-clipboard", iconClipboard, "剪贴板", a.activePane == paneClipboard, a.clipCfg.Enabled, 0, pal, func() {
					a.activePane = paneClipboard
					if a.clipSync != nil {
						a.clipHistory = a.clipSync.History()
					}
				})
				a.renderNavItem(c, "nav-files", iconFolder, "传文件", a.activePane == paneFiles, false, a.unreadFiles, pal, func() {
					a.activePane = paneFiles
					a.unreadFiles = 0
				})
				a.renderNavItem(c, "nav-tools", iconWrench, "设备与工具", a.activePane == paneTools, false, 0, pal, func() {
					a.activePane = paneTools
					if a.toolsTab == 1 && a.netcheckReport == nil && !a.netcheckRunning {
						a.runNetcheckAsync()
					} else if a.toolsTab == 2 {
						a.refreshServeAsync()
					} else if a.toolsTab == 3 {
						a.refreshExitNodesAsync()
					} else if a.toolsTab == 4 {
						a.refreshDNSStatusAsync()
					}
				})
				updCount := 0
				if a.availableUpdate != nil {
					updCount = 1
				}
				a.renderNavItem(c, "nav-settings", iconSettings, "设置", a.activePane == paneSettings, false, updCount, pal, func() {
					a.activePane = paneSettings
				})
			})

			ui.Spacer(c)
			ui.Divider(c)

			// Compact Online Peers Summary at sidebar bottom (borderless)
			var readyPeers []peerItem
			onlineCount := 0
			for _, p := range a.peers {
				if p.Online {
					onlineCount++
				}
				if p.Ready {
					readyPeers = append(readyPeers, p)
				}
			}
			ui.Column(c).FillWidth().Padding(10, 12).Gap(4).Children(func() {
				ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Textf(c, "在线设备 (%d)", len(readyPeers)).FontSize(11).Bold().TextColor(pal.muted).Grow(1)
					a.renderGhostIconButton(c, "side-refresh", iconRefresh, "刷新设备", false, a.refreshing, pal, a.refreshPeersAsync)
				})
				if len(readyPeers) > 0 {
					shown := readyPeers
					if len(shown) > 3 {
						shown = shown[:3]
					}
					for _, p := range shown {
						p := p
						row := ui.Row(c.Key("side-peer-"+p.Name)).FillWidth().Padding(5, 6).Radius(7).Gap(7).AlignItems(ui.Center)
						if row.Hovered() {
							row.Background(pal.soft)
						}
						if row.Clicked() {
							a.selected = p.Name
							a.activePane = paneFiles
						}
						row.Children(func() {
							ui.Box(c).Width(7).Height(7).Radius(4).Background(pal.ok)
							ui.Column(c).Grow(1).MinWidth(0).Gap(1).Children(func() {
								ui.Text(c, p.Name).FontSize(12).Bold().TextColor(pal.text).SingleLine().MaxLines(1)
								tag, _ := peerSpeedTag(p, a.pingResults[p.Name], pal)
								sub := p.OS
								if tag != "" && tag != p.OS {
									sub = p.OS + " · " + tag
								}
								ui.Text(c, sub).FontSize(10).TextColor(pal.muted).SingleLine().MaxLines(1)
							})
						})
					}
				} else if onlineCount > 0 {
					ui.Textf(c, "%d 台在线 · 未运行 TailCarry", onlineCount).FontSize(11).TextColor(pal.warn)
				} else {
					ui.Text(c, "暂无其他在线设备").FontSize(11).TextColor(pal.muted)
				}
			})
		})

		// Right main pane
		switch a.activePane {
		case paneFiles:
			a.renderFilesPane(c, pal)
		case paneTools:
			a.renderToolsPane(c, pal)
		case paneSettings:
			a.renderSettingsPane(c, pal)
		default:
			a.renderClipboardPane(c, pal)
		}
	})
}

func (a *desktopApp) renderNavItem(c *ui.Context, key string, ic *ui.SVG, label string, active, liveDot bool, badge int, pal brandPalette, onClick func()) {
	row := ui.Row(c.Key(key)).FillWidth().Padding(8, 11).Radius(8).Gap(9).AlignItems(ui.Center)
	fg := pal.text
	icCol := pal.muted
	if active {
		row.Background(pal.soft)
		fg = pal.text
		icCol = pal.primary
	} else if row.Hovered() {
		row.Background(pal.soft.Alpha(0.6))
		icCol = pal.text
	}
	if row.Clicked() {
		onClick()
	}
	row.Children(func() {
		ui.Icon(c, ic).Width(15).Height(15).TextColor(icCol)
		ui.Text(c, label).FontSize(13).Bold().TextColor(fg).Grow(1)
		if liveDot {
			ui.Box(c).Width(7).Height(7).Radius(4).Background(pal.ok)
		}
		if badge > 0 {
			ui.Box(c).Padding(1, 6).Radius(9).Background(pal.coral).Children(func() {
				ui.Textf(c, "%d", badge).FontSize(10).Bold().FontFeatures("tnum").TextColor(ui.Hex("#ffffff"))
			})
		}
	})
}

func isImageExt(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp":
		return true
	}
	return false
}

func legendDot(c *ui.Context, col ui.Color, label string, textCol ui.Color) {
	ui.Row(c).Gap(4).AlignItems(ui.Center).Children(func() {
		ui.Box(c).Width(7).Height(7).Radius(4).Background(col)
		ui.Text(c, label).FontSize(10).TextColor(textCol)
	})
}

func peerDotColor(p peerItem, pal brandPalette) ui.Color {
	if p.Ready {
		return pal.ok
	}
	if p.Online {
		return pal.warn
	}
	return pal.offline
}

func peerBadge(p peerItem, pal brandPalette) (string, ui.Color) {
	if p.Ready {
		return "TailCarry 就绪", pal.ok
	}
	if p.Online {
		return "在线 · 未运行 TailCarry", pal.warn
	}
	return "离线", pal.offline
}

func fmtBytes(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func peerSpeedTag(p peerItem, ps pingState, pal brandPalette) (string, ui.Color) {
	if !p.Online {
		return p.OS, pal.offline
	}
	if ps.Loading {
		return "测速中…", pal.muted
	}
	if ps.Done {
		if ps.Err != "" {
			return "超时", pal.coral
		}
		ms := formatLatency(ps.Latency)
		if ps.Direct {
			return ms + " P2P", pal.ok
		}
		if ps.Relay != "" {
			return fmt.Sprintf("%s DERP(%s)", ms, ps.Relay), pal.warn
		}
		return ms + " DERP", pal.warn
	}
	if p.CurAddr != "" {
		return "P2P", pal.ok
	}
	if p.Relay != "" {
		return fmt.Sprintf("DERP(%s)", p.Relay), pal.warn
	}
	return p.OS, pal.muted
}

func formatPingLong(ps pingState) string {
	if ps.Loading {
		return "测速中…"
	}
	if ps.Err != "" {
		return "测速超时"
	}
	ms := formatLatency(ps.Latency)
	if ps.Direct {
		if ps.Endpoint != "" {
			return fmt.Sprintf("P2P 直连 (%s) · %s", ps.Endpoint, ms)
		}
		return fmt.Sprintf("P2P 直连 · %s", ms)
	}
	if ps.Relay != "" {
		return fmt.Sprintf("DERP 中继 (%s) · %s", ps.Relay, ms)
	}
	return fmt.Sprintf("DERP 中继 · %s", ms)
}

func formatLatency(d time.Duration) string {
	if d < time.Millisecond {
		return "<1ms"
	}
	return fmt.Sprintf("%dms", d.Round(time.Millisecond).Milliseconds())
}

func singleLineSummary(s string, maxRunes int) string {
	s = strings.Join(strings.Fields(s), " ")
	runes := []rune(s)
	if len(runes) > maxRunes {
		return string(runes[:maxRunes]) + "…"
	}
	return s
}

// attachSelectCopyMenu auto-selects all text on right-click when nothing is
// selected, so the Copy action is immediately usable like WeChat.
func (a *desktopApp) attachSelectCopyMenu(txt ui.Element, fullText string, onOpen func()) {
	txt.ContextMenu(func(m *ui.Menu) {
		if onOpen != nil {
			onOpen()
		}
		start, end := txt.TextSelection()
		wasEmpty := start == end
		if wasEmpty {
			txt.SetTextSelection(0, len(fullText))
		}
		if m.Item("复制").Shortcut(ui.Cmd, ui.KeyC).Chosen() {
			toCopy := fullText
			if !wasEmpty {
				if parts := txt.SelectedTexts(); len(parts) > 0 {
					var sb strings.Builder
					for _, p := range parts {
						sb.WriteString(p.Text)
					}
					if sb.Len() > 0 {
						toCopy = sb.String()
					}
				}
			}
			mygo.Clipboard.WriteText(toCopy)
			a.statusText = "已复制到剪贴板"
		}
		m.Separator()
		if m.Item("全选").Shortcut(ui.Cmd, ui.KeyA).Chosen() {
			txt.SetTextSelection(0, len(fullText))
		}
	})
}
