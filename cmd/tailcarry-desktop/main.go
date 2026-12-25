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
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"tailcarry/internal/clipboard"
	"tailcarry/internal/config"
	"tailcarry/internal/events"
	"tailcarry/internal/i18n"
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

var version = "0.14.5"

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
	langPref         string
	allowAllTailnet  bool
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
	tsHealth         tsclient.HealthStatus
	tsHealthChecked  bool
	tsReady          atomic.Bool
	tsStarted        bool
	dismissedWarn    string
	peers            []peerItem
	pingResults      map[string]pingState
	pingingAll       bool
	selected         string
	peerPickerOpen   bool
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
	i18n.Set(savedCfg.Language)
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
		langPref:        i18n.NormalizePref(savedCfg.Language),
		allowAllTailnet: savedCfg.AllowAllTailnet,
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
		statusText:      i18n.T("status.connecting_ts"),
	}

	if items, err := evLog.Recent("", 300); err == nil {
		app.history = items
	}

	ts, err := tsclient.NewCLI()
	if err != nil {
		app.tsErr = err.Error()
		app.tsHealth = tsclient.HealthStatus{
			Kind:     tsclient.HealthNotInstalled,
			RawError: err.Error(),
		}
		app.tsHealthChecked = true
		app.statusText = i18n.Tf("status.ts_not_found", err.Error())
	} else {
		app.initTailscaleServices(ts, false)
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

func (a *desktopApp) initTailscaleServices(ts tsclient.Client, startClip bool) {
	if a.ts != nil || ts == nil {
		return
	}
	a.ts = ts
	a.clipSync = clipboard.NewSyncer(clipboard.Options{
		TS:     ts,
		Pusher: a.snd,
		Config: a.clipCfg,
		OnEvent: func(ev clipboard.SyncEvent) {
			mygo.RunOnMain(func() {
				a.onClipboardEvent(ev)
			})
		},
	})
	a.peerSrv = &peerapi.Server{
		TS:              ts,
		Store:           a.store,
		Events:          a.evLog,
		Clipboard:       a.clipSync,
		Allow:           peerapi.ParseAllowList(a.allow),
		AllowAllTailnet: a.allowAllTailnet,
		Version:         version,
	}
	go func() {
		_ = a.peerSrv.ListenAndServe(a.ctx, a.port)
	}()
	if startClip && !a.tsStarted {
		a.tsStarted = true
		a.clipSync.Start(a.ctx)
	}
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
	if a.clipSync != nil && !a.tsStarted {
		a.tsStarted = true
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

func (a *desktopApp) buildTrayMenu() *mygo.Menu {
	return mygo.NewMenu([]*mygo.MenuItem{
		{Label: i18n.T("tray.show"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow() }},
		{Label: i18n.T("tray.clipboard"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneClipboard
			a.showWindow()
			a.invalidate()
		}},
		{Label: i18n.T("tray.push_clip"), Click: func(*mygo.MenuItem, *mygo.Window) { a.pushClipboardAsync() }},
		mygo.Separator(),
		{Label: i18n.T("tray.files"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneFiles
			a.unreadFiles = 0
			a.showWindow()
			a.invalidate()
		}},
		{Label: i18n.T("tray.open_inbox"), Click: func(*mygo.MenuItem, *mygo.Window) { _ = mygo.Shell.OpenPath(a.inbox) }},
		{Label: i18n.T("tray.tools"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneTools
			a.showWindow()
			a.invalidate()
		}},
		{Label: i18n.T("tray.settings"), Click: func(*mygo.MenuItem, *mygo.Window) {
			a.activePane = paneSettings
			a.showWindow()
			a.invalidate()
		}},
		{Label: i18n.T("tray.check_upd"), Click: func(*mygo.MenuItem, *mygo.Window) { a.showWindow(); a.checkUpdateAsync(false) }},
		mygo.Separator(),
		{Label: i18n.T("tray.quit"), Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
	})
}

func (a *desktopApp) setupTray() {
	if a.tray != nil {
		return
	}
	tray, err := mygo.NewTray(mygo.TrayOptions{
		Icon:           trayIconLightPNG,
		IconIsTemplate: false,
		ToolTip:        i18n.T("tray.tooltip"),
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

	if runtime.GOOS == "linux" {
		tray.SetMenu(a.buildTrayMenu())
	} else {
		tray.OnClick(func() {
			if a.win.IsVisible() {
				a.win.Hide()
			} else {
				a.showWindow()
			}
		})
		tray.OnRightClick(func() {
			tray.SetMenu(a.buildTrayMenu())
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
		SSHUsers:        a.sshUsers,
		ShowTray:        a.showTrayCustom,
		Language:        a.langPref,
		AllowAllTailnet: a.allowAllTailnet,
		Clipboard:       a.clipCfg,
	}
	if a.customInbox {
		cfg.Inbox = a.inbox
	}
	return config.Save(cfg)
}

func (a *desktopApp) setAllowAllTailnet(allow bool) {
	a.allowAllTailnet = allow
	if a.peerSrv != nil {
		a.peerSrv.SetAllowAllTailnet(allow)
	}
	if allow {
		a.statusText = i18n.T("cfg.trust_all_on")
	} else {
		a.statusText = i18n.T("cfg.trust_self_only")
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
	}
	a.syncClipboardReadyPeers()
	a.invalidate()
}

func (a *desktopApp) isTrustedForClipboard(p tsclient.Peer) bool {
	if a.allowAllTailnet || strings.TrimSpace(a.allow) != "" {
		return true
	}
	if len(p.Tags) > 0 {
		return false
	}
	if a.self.Login != "" && !strings.EqualFold(p.Login, a.self.Login) {
		return false
	}
	return true
}

func (a *desktopApp) syncClipboardReadyPeers() {
	if a.clipSync == nil {
		return
	}
	var ready []tsclient.Peer
	for _, p := range a.peers {
		if p.Ready && a.isTrustedForClipboard(p.Peer) {
			ready = append(ready, p.Peer)
		}
	}
	a.clipSync.SetReadyPeers(ready)
}

func (a *desktopApp) setLanguage(pref string) {
	a.langPref = i18n.NormalizePref(pref)
	i18n.Set(a.langPref)
	if a.tray != nil && runtime.GOOS == "linux" {
		a.tray.SetMenu(a.buildTrayMenu())
	}
	a.statusText = i18n.T("cfg.lang_changed")
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
	}
	a.invalidate()
}

func (a *desktopApp) setShowTray(on bool) {
	a.showTray = on
	v := on
	a.showTrayCustom = &v
	if on {
		a.setupTray()
		a.statusText = i18n.T("tray.shown")
	} else {
		a.destroyTray()
		a.statusText = i18n.T("tray.hidden")
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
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
		summary := i18n.Tf("files.recv_notify", ev.SavedAs, fmtBytes(ev.Size))
		a.statusText = i18n.Tf("files.from_peer", ev.Peer, singleLineSummary(summary, 60))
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
	for {
		wait := 25 * time.Second
		if !a.tsReady.Load() {
			wait = 5 * time.Second
		}
		select {
		case <-a.ctx.Done():
			return
		case <-time.After(wait):
			a.refreshPeersAsync()
		}
	}
}

func (a *desktopApp) refreshPeersAsync() {
	mygo.RunOnMain(func() {
		a.refreshing = true
		a.invalidate()
	})
	go func() {
		ctx, cancel := context.WithTimeout(a.ctx, 8*time.Second)
		defer cancel()

		var (
			cli    tsclient.Client = a.ts
			newCLI tsclient.Client
			health tsclient.HealthStatus
		)
		if cli == nil {
			if c, err := tsclient.NewCLI(); err == nil {
				cli = c
				newCLI = c
				health = c.Health(ctx)
			} else {
				health = tsclient.HealthStatus{
					Kind:     tsclient.HealthNotInstalled,
					RawError: err.Error(),
				}
			}
		} else {
			health = cli.Health(ctx)
		}

		if !health.Ready() {
			mygo.RunOnMain(func() {
				if newCLI != nil {
					a.initTailscaleServices(newCLI, true)
				}
				a.refreshing = false
				a.tsHealth = health
				a.tsHealthChecked = true
				a.tsReady.Store(false)
				a.tsErr = health.RawError
				a.peers = nil
				if a.clipSync != nil {
					a.clipSync.SetReadyPeers(nil)
				}
				if health.RawError != "" {
					a.statusText = i18n.Tf("status.ts_not_ready", singleLineSummary(health.RawError, 60))
				} else {
					a.statusText = i18n.T("sidebar.ts_not_ready")
				}
				a.invalidate()
			})
			return
		}

		self, err := cli.Self(ctx)
		if err != nil {
			mygo.RunOnMain(func() {
				a.refreshing = false
				a.tsErr = err.Error()
				a.statusText = i18n.Tf("status.ts_not_ready", err.Error())
				a.invalidate()
			})
			return
		}
		peers, err := cli.Peers(ctx)
		if err != nil {
			mygo.RunOnMain(func() {
				a.refreshing = false
				a.tsErr = err.Error()
				a.statusText = i18n.Tf("status.peers_failed", err.Error())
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
			if newCLI != nil {
				a.initTailscaleServices(newCLI, true)
			}
			wasNotReady := !a.tsReady.Load()
			a.refreshing = false
			a.tsHealth = health
			a.tsHealthChecked = true
			a.tsReady.Store(true)
			a.tsErr = ""
			a.self = self
			a.peers = items
			a.syncClipboardReadyPeers()
			if a.selected == "" && len(items) > 0 {
				a.selected = items[0].Name
			}
			if wasNotReady || a.statusText == "" || a.statusText == i18n.T("status.connecting_ts") || strings.HasPrefix(a.statusText, "Tailscale ") || strings.HasPrefix(a.statusText, "正在连接") {
				a.statusText = i18n.Tf("status.ready_port", a.port)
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
			a.statusText = i18n.T("upd.checking")
		}
		a.invalidate()
	})
	go func() {
		rel, err := updater.Check(a.ctx, updater.DefaultRepo, version)
		mygo.RunOnMain(func() {
			a.checkingUpdate = false
			if err != nil {
				if !silent {
					a.statusText = i18n.Tf("upd.check_fail", err.Error())
				}
			} else if rel != nil {
				a.availableUpdate = rel
				a.statusText = i18n.Tf("upd.found", rel.TagName)
			} else if !silent {
				a.statusText = i18n.Tf("upd.latest", version)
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
	a.statusText = i18n.Tf("upd.downloading", rel.TagName)
	a.invalidate()

	go func() {
		err := updater.Apply(a.ctx, rel, func(done, total int64) {
			pct := 0.0
			if total > 0 {
				pct = float64(done) / float64(total)
			}
			mygo.RunOnMain(func() {
				a.updateProgress = pct
				a.statusText = i18n.Tf("upd.downloading_pct", rel.TagName, pct*100, fmtBytes(done), fmtBytes(total))
				a.invalidate()
			})
		})
		mygo.RunOnMain(func() {
			if err != nil {
				a.updating = false
				a.statusText = i18n.Tf("upd.failed", err.Error())
				a.invalidate()
				return
			}
			a.statusText = i18n.T("upd.restarting")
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
	a.statusText = i18n.Tf("peer.pinging_one", p.Name, ip)
	a.invalidate()

	go func(name string, targetIP tsclient.Peer) {
		addr, _ := targetIP.PrimaryIP()
		res, err := a.ts.Ping(a.ctx, addr)
		mygo.RunOnMain(func() {
			if err != nil {
				a.pingResults[name] = pingState{Done: true, Err: err.Error()}
				a.statusText = i18n.Tf("peer.ping_failed", name, err)
			} else {
				a.pingResults[name] = pingState{
					Done:     true,
					Latency:  res.Latency,
					Direct:   res.Direct,
					Relay:    res.Relay,
					Endpoint: res.Endpoint,
				}
				a.statusText = i18n.Tf("peer.ping_done", name, formatPingLong(a.pingResults[name]))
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
		a.statusText = i18n.T("peer.no_online_ping")
		a.invalidate()
		return
	}
	a.pingingAll = true
	a.statusText = i18n.Tf("peer.pinging_all", len(targets))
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
			a.statusText = i18n.Tf("peer.ping_all_done", len(targets))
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
								lbl := i18n.T("sidebar.upgrade")
								if a.updating {
									lbl = fmt.Sprintf("%.0f%%", a.updateProgress*100)
								}
								ui.Text(c, lbl).FontSize(10).Bold().TextColor(ui.Hex("#ffffff"))
							})
						} else {
							verBtn := ui.Box(c.Key("ver-btn")).Padding(2, 6).Radius(6).Tooltip(i18n.T("sidebar.check_update"))
							if verBtn.Hovered() && !a.checkingUpdate {
								verBtn.Background(pal.soft)
							}
							if verBtn.Clicked() && !a.checkingUpdate {
								a.checkUpdateAsync(false)
							}
							verBtn.Children(func() {
								lbl := "v" + version
								if a.checkingUpdate {
									lbl = i18n.T("sidebar.checking")
								}
								ui.Text(c, lbl).FontSize(10).TextColor(pal.muted)
							})
						}
					})
					selfLine := i18n.T("sidebar.connecting")
					selfCol := pal.muted
					if a.tsHealthChecked && !a.tsHealth.Ready() {
						selfLine, selfCol = a.tsGuardSidebarStatus(pal)
					} else if a.tsErr != "" {
						selfLine = i18n.T("sidebar.ts_not_ready")
					} else if a.self.Name != "" {
						ip, _ := a.self.PrimaryIP()
						selfLine = fmt.Sprintf("%s · %s", a.self.Name, ip)
					}
					selfTxt := ui.Text(c.Key("self-line"), selfLine).FontSize(10).TextColor(selfCol).SingleLine().MaxLines(1).Selectable()
					a.attachSelectCopyMenu(selfTxt, selfLine, nil)
				})
			})

			ui.Divider(c)

			// 4 Primary Navigation Items
			ui.Column(c).FillWidth().Padding(10, 10).Gap(4).Children(func() {
				a.renderNavItem(c, "nav-clipboard", iconClipboard, i18n.T("nav.clipboard"), a.activePane == paneClipboard, a.clipCfg.Enabled, 0, pal, func() {
					a.activePane = paneClipboard
					if a.clipSync != nil {
						a.clipHistory = a.clipSync.History()
					}
				})
				a.renderNavItem(c, "nav-files", iconFolder, i18n.T("nav.files"), a.activePane == paneFiles, false, a.unreadFiles, pal, func() {
					a.activePane = paneFiles
					a.unreadFiles = 0
				})
				a.renderNavItem(c, "nav-tools", iconWrench, i18n.T("nav.tools"), a.activePane == paneTools, false, 0, pal, func() {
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
				a.renderNavItem(c, "nav-settings", iconSettings, i18n.T("nav.settings"), a.activePane == paneSettings, false, updCount, pal, func() {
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
					ui.Text(c, i18n.Tf("sidebar.online_peers", len(readyPeers))).FontSize(11).Bold().TextColor(pal.muted).Grow(1)
					a.renderGhostIconButton(c, "side-refresh", iconRefresh, i18n.T("sidebar.refresh_peers"), false, a.refreshing, pal, a.refreshPeersAsync)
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
				} else if a.tsHealthChecked && !a.tsHealth.Ready() {
					ui.Text(c, i18n.T("tsguard.wait_ready")).FontSize(11).TextColor(pal.muted)
				} else if onlineCount > 0 {
					ui.Text(c, i18n.Tf("sidebar.online_no_app", onlineCount)).FontSize(11).TextColor(pal.warn)
				} else {
					ui.Text(c, i18n.T("sidebar.no_peers")).FontSize(11).TextColor(pal.muted)
				}
			})
		})

		// Right main pane
		if a.activePane == paneSettings {
			a.renderSettingsPane(c, pal)
		} else if a.tsHealthChecked && !a.tsHealth.Ready() {
			a.renderTailscaleGuardPane(c, pal)
		} else {
			ui.Column(c).Grow(1).MinWidth(0).FillHeight().Clip().Background(pal.mainBg).Children(func() {
				a.renderHealthWarningBanner(c, pal)
				switch a.activePane {
				case paneFiles:
					a.renderFilesPane(c, pal)
				case paneTools:
					a.renderToolsPane(c, pal)
				default:
					a.renderClipboardPane(c, pal)
				}
			})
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
		return i18n.T("peer.ready"), pal.ok
	}
	if p.Online {
		return i18n.T("peer.online_no_app"), pal.warn
	}
	return i18n.T("peer.offline"), pal.offline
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
		return i18n.T("peer.pinging"), pal.muted
	}
	if ps.Done {
		if ps.Err != "" {
			return i18n.T("peer.timeout"), pal.coral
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
		return i18n.T("peer.pinging")
	}
	if ps.Err != "" {
		return i18n.T("peer.ping_timeout")
	}
	ms := formatLatency(ps.Latency)
	if ps.Direct {
		if ps.Endpoint != "" {
			return fmt.Sprintf("%s (%s) · %s", i18n.T("peer.p2p"), ps.Endpoint, ms)
		}
		return fmt.Sprintf("%s · %s", i18n.T("peer.p2p"), ms)
	}
	if ps.Relay != "" {
		return fmt.Sprintf("%s (%s) · %s", i18n.T("peer.derp"), ps.Relay, ms)
	}
	return fmt.Sprintf("%s · %s", i18n.T("peer.derp"), ms)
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
		if m.Item(i18n.T("common.copy")).Shortcut(ui.Cmd, ui.KeyC).Chosen() {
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
			a.statusText = i18n.T("common.copied")
		}
		m.Separator()
		if m.Item(i18n.T("common.select_all")).Shortcut(ui.Cmd, ui.KeyA).Chosen() {
			txt.SetTextSelection(0, len(fullText))
		}
	})
}
