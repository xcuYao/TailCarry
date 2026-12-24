package main

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"tailcarry/internal/i18n"
	"tailcarry/internal/tsclient"
)

const (
	tailscaleDownloadURL = "https://tailscale.com/download"
	tailscaleAdminURL    = "https://login.tailscale.com/admin/machines"
)

func (a *desktopApp) openTailscaleApp() {
	if err := launchTailscaleApp(); err != nil {
		a.statusText = i18n.Tf("tsguard.launch_fail", err.Error())
	} else {
		a.statusText = i18n.T("tsguard.launch_ok")
	}
	a.invalidate()
}

func (a *desktopApp) tsGuardSidebarStatus(pal brandPalette) (string, ui.Color) {
	switch a.tsHealth.Kind {
	case tsclient.HealthNotInstalled:
		return i18n.T("tsguard.side_not_installed"), pal.warn
	case tsclient.HealthDaemonStopped:
		return i18n.T("tsguard.side_daemon_stopped"), pal.warn
	case tsclient.HealthNeedsLogin:
		return i18n.T("tsguard.side_needs_login"), pal.warn
	case tsclient.HealthNeedsMachineAuth:
		return i18n.T("tsguard.side_machine_auth"), pal.warn
	case tsclient.HealthStopped:
		return i18n.T("tsguard.side_stopped"), pal.warn
	case tsclient.HealthStarting:
		return i18n.T("tsguard.side_starting"), pal.muted
	case tsclient.HealthAccountIssue:
		return i18n.T("tsguard.side_account_issue"), pal.coral
	default:
		return i18n.T("sidebar.ts_not_ready"), pal.muted
	}
}

// renderHealthWarningBanner displays a compact, dismissible amber bar when
// Tailscale is Running but reports non-blocking health warnings.
func (a *desktopApp) renderHealthWarningBanner(c *ui.Context, pal brandPalette) {
	if !a.tsHealth.Ready() || len(a.tsHealth.Warnings) == 0 {
		return
	}
	msg := a.tsHealth.Warnings[0]
	if msg == "" || a.dismissedWarn == msg {
		return
	}
	ui.Column(c.Key("ts-health-banner")).FillWidth().MinWidth(0).Children(func() {
		ui.Row(c).FillWidth().MinWidth(0).
			Padding(8, 16).Gap(8).AlignItems(ui.Center).
			Background(pal.warn.Alpha(0.11)).
			Children(func() {
				ui.Icon(c, iconInfo).Width(14).Height(14).TextColor(pal.warn).Shrink(0)
				ui.Text(c, i18n.Tf("tsguard.health_banner", singleLineSummary(msg, 120))).
					FontSize(12).TextColor(pal.text).Grow(1).MinWidth(0).Wrap()
				btn := ui.Box(c.Key("ts-health-dismiss")).Padding(3, 9).Radius(6).Border(1, pal.warn.Alpha(0.35))
				if btn.Hovered() {
					btn.Background(pal.warn.Alpha(0.16))
				}
				if btn.Clicked() {
					a.dismissedWarn = msg
				}
				btn.Children(func() {
					ui.Text(c, i18n.T("tsguard.dismiss")).FontSize(11).Bold().TextColor(pal.warn)
				})
			})
		ui.Divider(c)
	})
}

// renderTailscaleGuardPane renders a friendly, actionable onboarding or
// recovery view in the main pane whenever Tailscale is not ready.
func (a *desktopApp) renderTailscaleGuardPane(c *ui.Context, pal brandPalette) {
	h := a.tsHealth

	var (
		badgeText string
		title     string
		desc      string
		accentCol = pal.warn
		heroIcon  = iconShieldAlert
		footHint  = i18n.T("tsguard.foot_auto")
	)

	switch h.Kind {
	case tsclient.HealthNotInstalled:
		badgeText = i18n.T("tsguard.not_installed.badge")
		title = i18n.T("tsguard.not_installed.title")
		desc = i18n.T("tsguard.not_installed.desc")
		accentCol = pal.primary
		heroIcon = iconLink
		footHint = i18n.T("tsguard.not_installed.foot")
	case tsclient.HealthDaemonStopped:
		badgeText = i18n.T("tsguard.daemon_stopped.badge")
		title = i18n.T("tsguard.daemon_stopped.title")
		desc = i18n.T("tsguard.daemon_stopped.desc")
	case tsclient.HealthNeedsLogin:
		badgeText = i18n.T("tsguard.needs_login.badge")
		title = i18n.T("tsguard.needs_login.title")
		desc = i18n.T("tsguard.needs_login.desc")
	case tsclient.HealthNeedsMachineAuth:
		badgeText = i18n.T("tsguard.machine_auth.badge")
		title = i18n.T("tsguard.machine_auth.title")
		desc = i18n.T("tsguard.machine_auth.desc")
	case tsclient.HealthStopped:
		badgeText = i18n.T("tsguard.stopped.badge")
		title = i18n.T("tsguard.stopped.title")
		desc = i18n.T("tsguard.stopped.desc")
	case tsclient.HealthStarting:
		badgeText = i18n.T("tsguard.starting.badge")
		title = i18n.T("tsguard.starting.title")
		desc = i18n.T("tsguard.starting.desc")
		accentCol = pal.primary
		heroIcon = iconLink
	default:
		badgeText = i18n.T("tsguard.account_issue.badge")
		title = i18n.T("tsguard.account_issue.title")
		desc = i18n.T("tsguard.account_issue.desc")
		accentCol = pal.coral
	}

	recheckLbl := i18n.T("tsguard.btn_recheck")
	if a.refreshing {
		recheckLbl = i18n.T("tsguard.btn_rechecking")
	}

	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Clip().Background(pal.mainBg).Children(func() {
		ui.Scroll(c.Key("tsguard-scroll")).Grow(1).MinWidth(0).FillWidth().Children(func() {
			ui.Column(c).FillWidth().MinWidth(0).Padding(48, 32, 32, 32).AlignItems(ui.Center).Gap(14).Children(func() {
				// Soft circular hero icon
				ui.Box(c).Width(56).Height(56).Radius(28).
					Background(accentCol.Alpha(0.11)).
					Center().
					Children(func() {
						ui.Icon(c, heroIcon).Width(26).Height(26).TextColor(accentCol)
					})

				// Status pill badge
				ui.Box(c).Padding(3, 11).Radius(12).Background(accentCol.Alpha(0.12)).Children(func() {
					ui.Text(c, badgeText).FontSize(11).Bold().TextColor(accentCol)
				})

				// Heading & concise explanation
				ui.Text(c, title).FontSize(20).Bold().TextColor(pal.text)
				ui.Box(c).MaxWidth(440).Children(func() {
					ui.Text(c, desc).FontSize(13).TextColor(pal.muted).Wrap().TextAlign(ui.Center)
				})

				// Body card: 3-step onboarding for NotInstalled, diagnostic summary for others
				if h.Kind == tsclient.HealthNotInstalled {
					ui.Column(c).Width(430).Padding(16, 18).Radius(12).
						Background(pal.cardBg).Border(1, pal.border).Gap(11).
						Children(func() {
							a.renderGuardStep(c, "1", i18n.T("tsguard.not_installed.step1"), pal)
							a.renderGuardStep(c, "2", i18n.T("tsguard.not_installed.step2"), pal)
							a.renderGuardStep(c, "3", i18n.T("tsguard.not_installed.step3"), pal)
						})
				} else {
					ui.Column(c).Width(430).Padding(14, 16).Radius(12).
						Background(pal.cardBg).Border(1, pal.border).Gap(9).
						Children(func() {
							localState := i18n.T("tsguard.diag_installed")
							localCol := pal.ok
							if h.Kind == tsclient.HealthDaemonStopped {
								localState = i18n.T("tsguard.diag_not_run")
								localCol = pal.warn
							}
							ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
								ui.Text(c, i18n.T("tsguard.diag_local")).Width(76).FontSize(12).TextColor(pal.muted).Shrink(0)
								ui.Box(c).Width(7).Height(7).Radius(4).Background(localCol).Shrink(0)
								ui.Text(c, localState).FontSize(12).Bold().TextColor(pal.text).Grow(1).MinWidth(0)
							})

							detail := h.RawError
							if detail == "" && len(h.Warnings) > 0 {
								detail = h.Warnings[0]
							}
							if detail == "" && h.BackendState != "" {
								detail = "BackendState: " + h.BackendState
							}
							if detail != "" {
								ui.Divider(c)
								ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
									ui.Text(c, i18n.T("tsguard.diag_detail")).Width(76).FontSize(12).TextColor(pal.muted).Shrink(0)
									ui.Box(c).Width(7).Height(7).Radius(4).Background(accentCol).Shrink(0)
									detTxt := ui.Text(c.Key("tsguard-detail-txt"), singleLineSummary(detail, 140)).
										FontSize(12).TextColor(pal.muted).Grow(1).MinWidth(0).Wrap().Selectable()
									a.attachSelectCopyMenu(detTxt, detail, nil)
								})
							}
						})
				}

				// Action buttons tailored to the exact state
				ui.Row(c).Padding(6, 0, 0, 0).Gap(10).AlignItems(ui.Center).Children(func() {
					switch h.Kind {
					case tsclient.HealthNotInstalled:
						a.renderPillButton(c, "tsg-dl", iconDownload, i18n.T("tsguard.not_installed.cta"), true, false, pal, func() {
							_ = mygo.Shell.OpenExternal(tailscaleDownloadURL)
						})
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)

					case tsclient.HealthDaemonStopped:
						a.renderPillButton(c, "tsg-start", iconExternalLink, i18n.T("tsguard.daemon_stopped.cta"), true, false, pal, a.openTailscaleApp)
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)

					case tsclient.HealthNeedsLogin:
						if h.AuthURL != "" {
							a.renderPillButton(c, "tsg-login-url", iconExternalLink, i18n.T("tsguard.needs_login.cta"), true, false, pal, func() {
								_ = mygo.Shell.OpenExternal(h.AuthURL)
							})
							a.renderPillButton(c, "tsg-open-app", iconLink, i18n.T("tsguard.btn_open_app"), false, false, pal, a.openTailscaleApp)
						} else {
							a.renderPillButton(c, "tsg-open-app", iconExternalLink, i18n.T("tsguard.btn_open_app"), true, false, pal, a.openTailscaleApp)
						}
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)

					case tsclient.HealthNeedsMachineAuth:
						a.renderPillButton(c, "tsg-admin", iconExternalLink, i18n.T("tsguard.machine_auth.cta"), true, false, pal, func() {
							_ = mygo.Shell.OpenExternal(tailscaleAdminURL)
						})
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)

					case tsclient.HealthStopped:
						a.renderPillButton(c, "tsg-open-app", iconExternalLink, i18n.T("tsguard.stopped.cta"), true, false, pal, a.openTailscaleApp)
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)

					case tsclient.HealthStarting:
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)

					default:
						a.renderPillButton(c, "tsg-open-app", iconExternalLink, i18n.T("tsguard.account_issue.cta"), true, false, pal, a.openTailscaleApp)
						a.renderPillButton(c, "tsg-admin", iconGlobe, i18n.T("tsguard.btn_admin"), false, false, pal, func() {
							_ = mygo.Shell.OpenExternal(tailscaleAdminURL)
						})
						a.renderPillButton(c, "tsg-recheck", iconRefresh, recheckLbl, false, a.refreshing, pal, a.refreshPeersAsync)
					}
				})
			})
		})

		// Footer status bar
		ui.Row(c).FillWidth().MinWidth(0).Padding(5, 18, 8, 18).Gap(12).AlignItems(ui.Center).Background(pal.sidebarBg).Children(func() {
			ui.Text(c, singleLineSummary(a.statusText, 76)).FontSize(11).TextColor(pal.muted).Grow(1).MinWidth(0).SingleLine().MaxLines(1)
			ui.Text(c, footHint).FontSize(11).TextColor(pal.muted).Shrink(0)
		})
	})
}

func (a *desktopApp) renderGuardStep(c *ui.Context, num, text string, pal brandPalette) {
	ui.Row(c).FillWidth().AlignItems(ui.Center).Gap(10).Children(func() {
		ui.Box(c).Width(20).Height(20).Radius(10).
			Background(pal.primary.Alpha(0.14)).
			Center().Shrink(0).
			Children(func() {
				ui.Text(c, num).FontSize(11).Bold().TextColor(pal.primary)
			})
		ui.Text(c, text).FontSize(12.5).TextColor(pal.text).Grow(1).MinWidth(0).Wrap()
	})
}
