package main

import (
	"fmt"
	"path/filepath"
	"runtime"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"tailcarry/internal/clipboard"
	"tailcarry/internal/config"
	"tailcarry/internal/events"
	"tailcarry/internal/i18n"
	"tailcarry/internal/peerapi"
)

const (
	githubRepoURL     = "https://github.com/xcuYao/TailCarry"
	githubReleasesURL = "https://github.com/xcuYao/TailCarry/releases"
	githubIssuesURL   = "https://github.com/xcuYao/TailCarry/issues"
)

func (a *desktopApp) pickInboxDirectory() {
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:            a.win,
			Title:             i18n.T("cfg.pick_inbox_title"),
			DefaultPath:       a.inbox,
			Directory:         true,
			CreateDirectories: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		mygo.RunOnMain(func() {
			a.applyNewInbox(paths[0], true)
		})
	}()
}

func (a *desktopApp) resetInboxDirectory() {
	a.applyNewInbox(defaultInbox(), false)
}

func (a *desktopApp) applyNewInbox(dir string, saveCustom bool) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		a.statusText = i18n.Tf("cfg.inbox_invalid", err.Error())
		a.invalidate()
		return
	}
	st, err := peerapi.NewStore(abs, a.maxSize)
	if err != nil {
		a.statusText = i18n.Tf("cfg.inbox_init_fail", err.Error())
		a.invalidate()
		return
	}
	evLog, err := events.Open(abs)
	if err != nil {
		a.statusText = i18n.Tf("cfg.ev_init_fail", err.Error())
		a.invalidate()
		return
	}

	a.customInbox = saveCustom
	a.inbox = abs
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
		a.invalidate()
		return
	}

	// Switch backend server and event watcher cleanly without restart.
	if a.stopWatch != nil {
		a.stopWatch()
	}
	a.store = st
	a.evLog = evLog
	if a.peerSrv != nil {
		a.peerSrv.SetInbox(st, evLog)
	}
	if items, err := evLog.Recent("", 300); err == nil {
		a.history = items
	} else {
		a.history = nil
	}
	a.startEventWatcher()
	a.statusText = i18n.Tf("cfg.inbox_updated", abs)
	a.invalidate()
}

func (a *desktopApp) renderSettingsPane(c *ui.Context, pal brandPalette) {
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Clip().Background(pal.mainBg).Children(func() {
		// Header
		ui.Row(c).FillWidth().Padding(14, 20).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, i18n.T("cfg.title")).FontSize(16).Bold().TextColor(pal.text)
		})
		ui.Divider(c)

		// Settings body
		ui.Scroll(c.Key("settings-scroll")).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Padding(20, 24).Gap(16).Children(func() {
				// Card 0: Language selector
				ui.Row(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).AlignItems(ui.Center).Gap(14).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, i18n.T("cfg.language")).FontSize(14).Bold().TextColor(pal.text)
						ui.Text(c, i18n.T("cfg.language_desc")).FontSize(12).TextColor(pal.muted)
					})
					ui.Row(c).Padding(2).Radius(8).Background(pal.sidebarBg).Gap(2).Children(func() {
						a.renderModeChip(c, "cfg-lang-auto", i18n.T("cfg.lang_auto"), a.langPref == i18n.LangAuto, pal, func() {
							a.setLanguage(i18n.LangAuto)
						})
						a.renderModeChip(c, "cfg-lang-zh", i18n.T("cfg.lang_zh"), a.langPref == i18n.LangZH, pal, func() {
							a.setLanguage(i18n.LangZH)
						})
						a.renderModeChip(c, "cfg-lang-en", i18n.T("cfg.lang_en"), a.langPref == i18n.LangEN, pal, func() {
							a.setLanguage(i18n.LangEN)
						})
					})
				})

				// Card 1: Inbox path
				ui.Column(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).Gap(12).Children(func() {
					ui.Column(c).Gap(2).Children(func() {
						ui.Text(c, i18n.T("cfg.inbox")).FontSize(14).Bold().TextColor(pal.text)
						ui.Text(c, i18n.T("cfg.inbox_desc")).FontSize(12).TextColor(pal.muted)
					})

					ui.Box(c).FillWidth().Padding(10, 12).Radius(8).Border(1, pal.border).Background(pal.mainBg).Children(func() {
						ui.Text(c.Key("cfg-inbox-path"), a.inbox).FontSize(12).TextColor(pal.text).Wrap().Selectable()
					})

					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						a.renderPillButton(c, "cfg-pick-inbox", iconFolder, i18n.T("cfg.pick_inbox"), true, false, pal, a.pickInboxDirectory)
						a.renderPillButton(c, "cfg-open-inbox", iconExternalLink, i18n.T("cfg.open_inbox"), false, false, pal, func() {
							_ = mygo.Shell.OpenPath(a.inbox)
						})
						a.renderPillButton(c, "cfg-reset-inbox", iconRefresh, i18n.T("cfg.reset_inbox"), false, a.inbox == defaultInbox(), pal, a.resetInboxDirectory)
					})
				})

				// Card 1.5: macOS menu bar (status bar) icon toggle
				if runtime.GOOS == "darwin" {
					ui.Row(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).AlignItems(ui.Center).Gap(14).Children(func() {
						ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
							ui.Text(c, i18n.T("cfg.tray_title")).FontSize(14).Bold().TextColor(pal.text)
							ui.Text(c, i18n.T("cfg.tray_desc")).FontSize(12).TextColor(pal.muted)
						})
						show := a.showTray
						if ui.Switch(c.Key("cfg-show-tray"), &show).Changed() {
							a.setShowTray(show)
						}
					})
				}

				// Card 1.8: Clipboard sync settings
				a.renderClipboardSettingsCard(c, pal)

				// Card 1.9: Peer trust policy (same-owner default)
				ui.Row(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).AlignItems(ui.Center).Gap(14).Children(func() {
					ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
						ui.Text(c, i18n.T("cfg.trust_title")).FontSize(14).Bold().TextColor(pal.text)
						ui.Text(c, i18n.T("cfg.trust_desc")).FontSize(12).TextColor(pal.muted).Wrap()
					})
					allowAll := a.allowAllTailnet
					if ui.Switch(c.Key("cfg-allow-all-tailnet"), &allowAll).Changed() {
						a.setAllowAllTailnet(allowAll)
					}
				})

				// Card 2: Version & Updater
				ui.Column(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).Gap(12).Children(func() {
					ui.Row(c).AlignItems(ui.Center).Gap(12).Children(func() {
						if bmp := a.logoBitmapFor(c.Theme().Dark); bmp != nil {
							ui.Image(c, bmp).Width(44).Height(44).Radius(10)
						}
						ui.Column(c).Grow(1).Gap(3).Children(func() {
							ui.Textf(c, "TailCarry  v%s", version).FontSize(15).Bold().TextColor(pal.text)
							verDesc := i18n.T("cfg.app_desc")
							if a.availableUpdate != nil {
								verDesc = i18n.Tf("cfg.new_ver_desc", a.availableUpdate.TagName)
							}
							ui.Text(c, verDesc).FontSize(12).TextColor(pal.muted).Wrap()
						})
					})

					if a.updating {
						ui.Column(c).FillWidth().Gap(4).Children(func() {
							ui.Textf(c, i18n.T("cfg.downloading"), a.updateProgress*100).FontSize(12).TextColor(pal.primary)
							ui.Progress(c.Key("cfg-upd-prog"), a.updateProgress).FillWidth()
						})
					}

					ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
						checkLbl := i18n.T("cfg.check_upd")
						if a.checkingUpdate {
							checkLbl = i18n.T("sidebar.checking")
						}
						a.renderPillButton(c, "cfg-check-upd", iconRefresh, checkLbl, false, a.checkingUpdate || a.updating, pal, func() {
							a.checkUpdateAsync(false)
						})
						if a.availableUpdate != nil {
							updBtn := ui.Row(c.Key("cfg-apply-upd")).Padding(7, 14).Radius(8).Gap(6).
								AlignItems(ui.Center).Background(pal.coral)
							if updBtn.Hovered() && !a.updating {
								updBtn.Opacity(0.9)
							}
							if updBtn.Clicked() && !a.updating {
								a.applyUpdateAsync()
							}
							updBtn.Children(func() {
								ui.Icon(c, iconDownload).Width(14).Height(14).TextColor(ui.Hex("#ffffff"))
								lbl := i18n.Tf("cfg.upgrade_to", a.availableUpdate.TagName)
								if a.updating {
									lbl = i18n.Tf("cfg.upgrading", a.updateProgress*100)
								}
								ui.Text(c, lbl).FontSize(12).Bold().TextColor(ui.Hex("#ffffff"))
							})
						}
					})
				})

				// Card 3: GitHub & Links
				ui.Column(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).Gap(10).Children(func() {
					ui.Text(c, i18n.T("cfg.links_title")).FontSize(14).Bold().TextColor(pal.text)
					a.renderLinkRow(c, "link-repo", i18n.T("cfg.link_repo"), githubRepoURL, pal)
					ui.Divider(c)
					a.renderLinkRow(c, "link-releases", i18n.T("cfg.link_releases"), githubReleasesURL, pal)
					ui.Divider(c)
					a.renderLinkRow(c, "link-issues", i18n.T("cfg.link_issues"), githubIssuesURL, pal)
				})
			})
		})

		// Footer status bar
		ui.Row(c).FillWidth().MinWidth(0).Padding(5, 18, 8, 18).Gap(12).AlignItems(ui.Center).Background(pal.sidebarBg).Children(func() {
			ui.Text(c, singleLineSummary(a.statusText, 80)).FontSize(11).TextColor(pal.muted).Grow(1).MinWidth(0).SingleLine().MaxLines(1)
			ui.Text(c, "MIT License").FontSize(11).TextColor(pal.muted).Shrink(0)
		})
	})
}

func (a *desktopApp) renderClipboardSettingsCard(c *ui.Context, pal brandPalette) {
	supported := clipboard.Supported()
	ui.Column(c).FillWidth().Padding(16, 18).Radius(14).Border(1, pal.border).Background(pal.cardBg).Gap(12).Children(func() {
		ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(14).Children(func() {
			ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(c, i18n.T("cfg.clip_title")).FontSize(14).Bold().TextColor(pal.text)
				if !supported {
					ui.Text(c, i18n.T("cfg.clip_unsup")).FontSize(12).TextColor(pal.warn)
				} else {
					ui.Text(c, i18n.T("cfg.clip_desc")).FontSize(12).TextColor(pal.muted)
				}
			})
			if supported {
				enabled := a.clipCfg.Enabled
				if ui.Switch(c.Key("cfg-clip-enabled"), &enabled).Changed() {
					a.setClipboardEnabled(enabled)
				}
			}
		})

		if supported && a.clipCfg.Enabled {
			mode := a.clipCfg.EffectiveMode()
			ui.Column(c).FillWidth().Gap(6).Children(func() {
				ui.Text(c, i18n.T("cfg.clip_mode")).FontSize(12).Bold().TextColor(pal.text)
				ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
					a.renderPillButton(c, "cfg-clip-auto", iconRefresh, i18n.T("cfg.clip_auto"), mode == config.ClipboardModeAuto, false, pal, func() {
						a.setClipboardMode(config.ClipboardModeAuto)
					})
					a.renderPillButton(c, "cfg-clip-manual", iconSend, i18n.T("cfg.clip_manual"), mode == config.ClipboardModeManual, false, pal, func() {
						a.setClipboardMode(config.ClipboardModeManual)
					})
				})
				if mode == config.ClipboardModeManual {
					ui.Text(c, i18n.T("cfg.clip_manual_hint")).FontSize(11).TextColor(pal.muted).Wrap()
				}
			})

			curMB := a.clipCfg.EffectiveMaxImageMB()
			ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(8).Children(func() {
				ui.Text(c, i18n.T("cfg.clip_limit")).FontSize(12).Bold().TextColor(pal.text)
				for _, mb := range []int{10, 20, 50} {
					mb := mb
					a.renderPillButton(c, fmt.Sprintf("cfg-clip-mb-%d", mb), iconImage, fmt.Sprintf("%d MB", mb), curMB == mb, false, pal, func() {
						a.setClipboardMaxImageMB(mb)
					})
				}
			})

			ui.Row(c).Gap(8).AlignItems(ui.Center).Children(func() {
				a.renderPillButton(c, "cfg-clip-open-hist", iconClipboard, i18n.T("cfg.clip_open_hist"), false, false, pal, func() {
					a.activePane = paneClipboard
					if a.clipSync != nil {
						a.clipHistory = a.clipSync.History()
					}
				})
				pushLbl := i18n.T("cfg.clip_push_now")
				if a.clipPushing {
					pushLbl = i18n.T("clip.pushing")
				}
				a.renderPillButton(c, "cfg-clip-push-now", iconSend, pushLbl, true, a.clipPushing, pal, a.pushClipboardAsync)
			})
		}
	})
}

func (a *desktopApp) renderGhostIconButton(c *ui.Context, key string, ic *ui.SVG, tip string, active, disabled bool, pal brandPalette, onClick func()) {
	btn := ui.Box(c.Key(key)).Width(28).Height(28).Radius(7).Center().Tooltip(tip)
	icCol := pal.muted
	if active {
		btn.Background(pal.primary.Alpha(0.12))
		icCol = pal.primary
	} else if !disabled && btn.Hovered() {
		btn.Background(pal.soft)
		icCol = pal.text
	}
	if disabled {
		btn.Opacity(0.4)
	} else if btn.Clicked() {
		onClick()
	}
	btn.Children(func() {
		ui.Icon(c, ic).Width(14).Height(14).TextColor(icCol)
	})
}

func (a *desktopApp) renderIconButton(c *ui.Context, key string, ic *ui.SVG, tip string, active, disabled, badge bool, pal brandPalette, onClick func()) {
	btn := ui.Box(c.Key(key)).Width(30).Height(30).Radius(8).Center().Tooltip(tip)
	icCol := pal.muted
	if active {
		btn.Background(pal.soft).Border(1, pal.primary.Alpha(0.5))
		icCol = pal.primary
	} else if !disabled && btn.Hovered() {
		btn.Background(pal.soft).Border(1, pal.border)
		icCol = pal.primary
	} else {
		btn.Background(pal.cardBg).Border(1, pal.border)
	}
	if disabled {
		btn.Opacity(0.45)
	} else if btn.Clicked() {
		onClick()
	}
	btn.Children(func() {
		ui.Icon(c, ic).Width(15).Height(15).TextColor(icCol)
		if badge {
			ui.Box(c).Absolute().Top(4).Right(4).Width(6).Height(6).Radius(3).Background(pal.coral)
		}
	})
}

func (a *desktopApp) renderPillButton(c *ui.Context, key string, ic *ui.SVG, label string, primary, disabled bool, pal brandPalette, onClick func()) {
	btn := ui.Row(c.Key(key)).Padding(7, 13).Radius(8).Gap(6).AlignItems(ui.Center).Shrink(0)
	fg := pal.text
	icCol := pal.primary
	if primary {
		bg := pal.primary
		if btn.Hovered() && !disabled {
			bg = pal.primaryDark
		}
		btn.Background(bg)
		fg = pal.primaryText
		icCol = pal.primaryText
	} else {
		bg := pal.mainBg
		if btn.Hovered() && !disabled {
			bg = pal.soft
		}
		btn.Background(bg).Border(1, pal.border)
	}
	if disabled {
		btn.Opacity(0.5)
	} else if btn.Clicked() {
		onClick()
	}
	btn.Children(func() {
		ui.Icon(c, ic).Width(14).Height(14).TextColor(icCol).Shrink(0)
		ui.Text(c, label).FontSize(12).Bold().TextColor(fg).SingleLine()
	})
}

func (a *desktopApp) renderLinkRow(c *ui.Context, key, title, targetURL string, pal brandPalette) {
	row := ui.Row(c.Key(key)).FillWidth().Padding(6, 8).Radius(8).AlignItems(ui.Center).Gap(8)
	if row.Hovered() {
		row.Background(pal.soft)
	}
	if row.Clicked() {
		_ = mygo.Shell.OpenExternal(targetURL)
	}
	row.Children(func() {
		ui.Column(c).Grow(1).Gap(2).Children(func() {
			ui.Text(c, title).FontSize(13).Bold().TextColor(pal.text)
			ui.Text(c, targetURL).FontSize(11).TextColor(pal.primary)
		})
		ui.Icon(c, iconExternalLink).Width(14).Height(14).TextColor(pal.muted)
	})
}
