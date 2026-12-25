package main

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"tailcarry/internal/clipboard"
	"tailcarry/internal/config"
	"tailcarry/internal/i18n"
)

func (a *desktopApp) setClipboardEnabled(on bool) {
	a.clipCfg.Enabled = on
	if a.clipSync != nil {
		a.clipSync.UpdateConfig(a.ctx, a.clipCfg)
	}
	if on {
		if a.clipCfg.EffectiveMode() == config.ClipboardModeManual {
			a.statusText = i18n.T("clip.enabled_manual")
		} else {
			a.statusText = i18n.T("clip.enabled_auto")
		}
	} else {
		a.statusText = i18n.T("clip.disabled")
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
	}
	a.invalidate()
}

func (a *desktopApp) setClipboardMode(mode string) {
	a.clipCfg.Mode = mode
	if a.clipSync != nil {
		a.clipSync.UpdateConfig(a.ctx, a.clipCfg)
	}
	if mode == config.ClipboardModeManual {
		a.statusText = i18n.T("clip.mode_set_manual")
	} else {
		a.statusText = i18n.T("clip.mode_set_auto")
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
	}
	a.invalidate()
}

func (a *desktopApp) setClipboardMaxImageMB(mb int) {
	a.clipCfg.MaxImageMB = mb
	if a.clipSync != nil {
		a.clipSync.UpdateConfig(a.ctx, a.clipCfg)
	}
	a.statusText = i18n.Tf("clip.max_mb_set", mb)
	if err := a.saveConfig(); err != nil {
		a.statusText = i18n.Tf("status.save_cfg_failed", err.Error())
	}
	a.invalidate()
}

func (a *desktopApp) onClipboardEvent(ev clipboard.SyncEvent) {
	if a.clipSync != nil {
		a.clipHistory = a.clipSync.History()
	}
	kindLabel := i18n.T("clip.kind_text")
	if ev.Type == clipboard.TypeImage {
		kindLabel = i18n.T("clip.kind_image")
	}
	switch ev.Kind {
	case "received":
		if i18n.IsZH() {
			a.statusText = i18n.Tf("clip.synced_from", ev.Origin, kindLabel, fmtBytes(int64(ev.Size)))
		} else {
			a.statusText = i18n.Tf("clip.synced_from", kindLabel, ev.Origin, fmtBytes(int64(ev.Size)))
		}
	case "pushed":
		if len(ev.SentPeers) > 0 {
			a.statusText = i18n.Tf("clip.pushed_to_n", kindLabel, fmtBytes(int64(ev.Size)), len(ev.SentPeers))
		}
	}
	a.invalidate()
}

func (a *desktopApp) pushClipboardAsync() {
	if a.clipPushing {
		return
	}
	if a.clipSync == nil || !clipboard.Supported() {
		a.statusText = i18n.T("clip.push_unavail")
		a.invalidate()
		return
	}
	a.clipPushing = true
	a.statusText = i18n.T("clip.pushing_status")
	a.invalidate()

	go func() {
		res, err := a.clipSync.PushNow(a.ctx)
		mygo.RunOnMain(func() {
			a.clipPushing = false
			if a.clipSync != nil {
				a.clipHistory = a.clipSync.History()
			}
			switch {
			case err == nil && len(res.SentPeers) > 0:
				kind := i18n.T("clip.kind_text")
				if res.Item.Type == clipboard.TypeImage {
					kind = i18n.T("clip.kind_image")
				}
				a.statusText = i18n.Tf("clip.pushed_to_list", kind, fmtBytes(int64(len(res.Item.Data))), strings.Join(res.SentPeers, ", "))
			case err == nil:
				a.statusText = i18n.T("clip.no_peer_accept")
			case errors.Is(err, clipboard.ErrSensitive):
				a.statusText = i18n.T("clip.skipped_sens")
			case errors.Is(err, clipboard.ErrTooLarge):
				a.statusText = i18n.Tf("clip.too_large", a.clipCfg.EffectiveMaxImageMB())
			case errors.Is(err, clipboard.ErrEmpty):
				a.statusText = i18n.T("clip.empty_now")
			default:
				a.statusText = i18n.Tf("clip.push_failed", err.Error())
			}
			a.invalidate()
		})
	}()
}

func (a *desktopApp) useClipboardHistory(id string) {
	if a.clipSync == nil {
		return
	}
	entry, err := a.clipSync.UseHistory(id)
	if err != nil {
		a.statusText = i18n.Tf("clip.write_failed", err.Error())
		a.invalidate()
		return
	}
	a.clipHistory = a.clipSync.History()
	kind := i18n.T("clip.kind_text")
	if entry.Type == clipboard.TypeImage {
		kind = i18n.T("clip.kind_image")
	}
	a.statusText = i18n.Tf("clip.written_local", kind, fmtBytes(int64(entry.Size)))
	a.invalidate()
}

func (a *desktopApp) pushClipboardHistoryAsync(id string) {
	if a.clipSync == nil || a.clipPushing {
		return
	}
	a.clipPushing = true
	a.statusText = i18n.T("clip.pushing_hist")
	a.invalidate()

	go func() {
		res, err := a.clipSync.PushHistory(a.ctx, id)
		mygo.RunOnMain(func() {
			a.clipPushing = false
			if a.clipSync != nil {
				a.clipHistory = a.clipSync.History()
			}
			if err != nil {
				a.statusText = i18n.Tf("clip.push_hist_fail", err.Error())
			} else if len(res.SentPeers) == 0 {
				a.statusText = i18n.T("clip.push_hist_none")
			} else {
				a.statusText = i18n.Tf("clip.push_hist_ok", strings.Join(res.SentPeers, ", "))
			}
			a.invalidate()
		})
	}()
}

func (a *desktopApp) thumbForClip(e clipboard.HistoryEntry) *ui.Bitmap {
	if e.Type != clipboard.TypeImage || len(e.Data) == 0 {
		return nil
	}
	if a.clipThumbs == nil {
		a.clipThumbs = map[string]*ui.Bitmap{}
	}
	if bmp, ok := a.clipThumbs[e.Hash]; ok {
		return bmp
	}
	bmp, err := ui.DecodeBitmapScaled(e.Data, 160)
	if err != nil {
		return nil
	}
	if len(a.clipThumbs) > 40 {
		a.clipThumbs = map[string]*ui.Bitmap{}
	}
	a.clipThumbs[e.Hash] = bmp
	return bmp
}

func (a *desktopApp) renderClipboardPane(c *ui.Context, pal brandPalette) {
	ui.Column(c).Grow(1).MinWidth(0).FillHeight().Clip().Background(pal.mainBg).Children(func() {
		// Header: Title + Native Switch + Segmented Mode + Actions
		ui.Row(c).FillWidth().MinWidth(0).Padding(12, 20).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, i18n.T("clip.title")).FontSize(15).Bold().TextColor(pal.text)

			if clipboard.Supported() {
				enabled := a.clipCfg.Enabled
				if ui.Switch(c.Key("clip-hdr-enabled"), &enabled).Changed() {
					a.setClipboardEnabled(enabled)
				}
				if a.clipCfg.Enabled {
					mode := a.clipCfg.EffectiveMode()
					ui.Row(c).Padding(2).Radius(8).Background(pal.sidebarBg).Gap(2).Children(func() {
						a.renderModeChip(c, "clip-mode-auto", i18n.T("clip.mode_auto"), mode == config.ClipboardModeAuto, pal, func() {
							a.setClipboardMode(config.ClipboardModeAuto)
						})
						a.renderModeChip(c, "clip-mode-manual", i18n.T("clip.mode_manual"), mode == config.ClipboardModeManual, pal, func() {
							a.setClipboardMode(config.ClipboardModeManual)
						})
					})
				}
			} else {
				ui.Text(c, i18n.T("clip.unsupported")).FontSize(11).TextColor(pal.warn)
			}

			ui.Spacer(c)

			pushLbl := i18n.T("clip.push_now")
			if a.clipPushing {
				pushLbl = i18n.T("clip.pushing")
			}
			a.renderPillButton(c, "clip-hdr-push", iconSend, pushLbl, false, a.clipPushing || !clipboard.Supported(), pal, a.pushClipboardAsync)
			a.renderGhostIconButton(c, "clip-hdr-clear", iconTrash, i18n.T("clip.clear"), false, len(a.clipHistory) == 0, pal, func() {
				if a.clipSync != nil {
					a.clipSync.ClearHistory()
					a.clipHistory = nil
					a.clipThumbs = map[string]*ui.Bitmap{}
					a.statusText = i18n.T("clip.cleared")
				}
			})
		})
		ui.Divider(c)

		// Compact search & filter strip
		ui.Row(c).FillWidth().Padding(8, 20).AlignItems(ui.Center).Gap(8).Background(pal.mainBg).Children(func() {
			ui.TextInput(c.Key("clip-search-input"), &a.clipSearch).Grow(1).MinWidth(140).Placeholder(i18n.T("clip.search_ph"))
			filters := []struct {
				id    string
				label string
			}{
				{"", i18n.T("common.all")},
				{string(clipboard.TypeText), i18n.T("clip.filter_text")},
				{string(clipboard.TypeImage), i18n.T("clip.filter_image")},
			}
			for _, f := range filters {
				f := f
				active := a.clipFilter == f.id
				btn := ui.Box(c.Key("clip-flt-"+f.id)).Padding(4, 10).Radius(7)
				if active {
					btn.Background(pal.soft)
				} else if btn.Hovered() {
					btn.Background(pal.cardBg)
				}
				if btn.Clicked() {
					a.clipFilter = f.id
				}
				btn.Children(func() {
					fg := pal.muted
					if active {
						fg = pal.text
					}
					ui.Text(c, f.label).FontSize(12).Bold().TextColor(fg)
				})
			}
			ui.Textf(c, "%d / %d", len(a.clipHistory), clipboard.DefaultHistoryLimit).FontSize(11).FontFeatures("tnum").TextColor(pal.muted).Shrink(0)
		})
		ui.Divider(c)

		// Filtered list
		q := strings.ToLower(strings.TrimSpace(a.clipSearch))
		var visible []clipboard.HistoryEntry
		for _, e := range a.clipHistory {
			if a.clipFilter != "" && string(e.Type) != a.clipFilter {
				continue
			}
			if q != "" {
				if e.Type != clipboard.TypeText || !strings.Contains(strings.ToLower(string(e.Data)), q) {
					continue
				}
			}
			visible = append(visible, e)
		}

		// Borderless hairline-divided history list
		ui.Scroll(c.Key("clip-hist-scroll")).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				if len(visible) == 0 {
					ui.Column(c).FillWidth().Padding(56, 24).Gap(8).AlignItems(ui.Center).Children(func() {
						ui.Icon(c, iconClipboard).Width(28).Height(28).TextColor(pal.muted)
						if !a.clipCfg.Enabled && len(a.clipHistory) == 0 {
							ui.Text(c, i18n.T("clip.empty_off_title")).FontSize(14).Bold().TextColor(pal.text)
							ui.Text(c, i18n.T("clip.empty_off_sub")).FontSize(12).TextColor(pal.muted)
						} else if len(a.clipHistory) == 0 {
							ui.Text(c, i18n.T("clip.empty_title")).FontSize(14).Bold().TextColor(pal.text)
							ui.Text(c, i18n.T("clip.empty_sub")).FontSize(12).TextColor(pal.muted)
						} else {
							ui.Text(c, i18n.T("clip.empty_match")).FontSize(13).TextColor(pal.muted)
						}
					})
					return
				}

				for idx, entry := range visible {
					if idx > 0 {
						ui.Divider(c)
					}
					a.renderClipboardHistoryCard(c, idx, entry, pal)
				}
			})
		})

		// Slim footer status bar
		ui.Divider(c)
		ui.Row(c).FillWidth().MinWidth(0).Padding(5, 20, 6, 20).Gap(12).AlignItems(ui.Center).Background(pal.sidebarBg).Children(func() {
			ui.Text(c, singleLineSummary(a.statusText, 80)).FontSize(11).TextColor(pal.muted).Grow(1).MinWidth(0).SingleLine().MaxLines(1)
			ui.Text(c, i18n.T("clip.footer_hint")).FontSize(11).TextColor(pal.muted).Shrink(0)
		})
	})
}

func (a *desktopApp) renderModeChip(c *ui.Context, key, label string, active bool, pal brandPalette, onClick func()) {
	chip := ui.Box(c.Key(key)).Padding(3, 10).Radius(6)
	fg := pal.muted
	if active {
		chip.Background(pal.mainBg)
		fg = pal.text
	} else if chip.Hovered() {
		fg = pal.text
	}
	if chip.Clicked() && !active {
		onClick()
	}
	chip.Children(func() {
		ui.Text(c, label).FontSize(11).Bold().TextColor(fg)
	})
}

func (a *desktopApp) renderClipboardHistoryCard(c *ui.Context, _ int, e clipboard.HistoryEntry, pal brandPalette) {
	row := ui.Row(c.Key("clip-row-"+e.ID)).FillWidth().Padding(13, 20).AlignItems(ui.Center).Gap(12)
	if row.Hovered() {
		row.Background(pal.cardBg)
	}
	if row.Clicked() {
		a.useClipboardHistory(e.ID)
	}
	row.ContextMenu(func(m *ui.Menu) {
		if m.Item(i18n.T("clip.copy_local")).Chosen() {
			a.useClipboardHistory(e.ID)
		}
		if m.Item(i18n.T("clip.push_peers")).Disabled(a.clipPushing).Chosen() {
			a.pushClipboardHistoryAsync(e.ID)
		}
		m.Separator()
		pinLbl := i18n.T("clip.pin_action")
		if e.Pinned {
			pinLbl = i18n.T("clip.unpin_tip")
		}
		if m.Item(pinLbl).Chosen() {
			if a.clipSync != nil {
				if pinned, ok := a.clipSync.TogglePinHistory(e.ID); ok {
					a.clipHistory = a.clipSync.History()
					if pinned {
						a.statusText = i18n.T("clip.pinned_msg")
					} else {
						a.statusText = i18n.T("clip.unpinned_msg")
					}
				}
			}
		}
		if m.Item(i18n.T("common.delete")).Chosen() {
			if a.clipSync != nil {
				a.clipSync.DeleteHistory(e.ID)
				a.clipHistory = a.clipSync.History()
			}
		}
	})
	row.Children(func() {
		if e.Type == clipboard.TypeImage {
			if bmp := a.thumbForClip(e); bmp != nil {
				ui.Image(c, bmp).Width(52).Height(40).Radius(6)
			} else {
				ui.Box(c).Width(52).Height(40).Radius(6).Center().Background(pal.sidebarBg).Children(func() {
					ui.Icon(c, iconImage).Width(18).Height(18).TextColor(pal.muted)
				})
			}
		}

		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			if e.Type == clipboard.TypeImage {
				dim := i18n.T("clip.img_label")
				if e.Width > 0 && e.Height > 0 {
					dim = i18n.Tf("clip.img_dim", e.Width, e.Height)
				}
				ui.Text(c, dim).FontSize(13).Bold().TextColor(pal.text)
			} else {
				preview := clipTextPreview(string(e.Data), 180)
				ui.Text(c, preview).FontSize(13).TextColor(pal.text).Wrap().MaxLines(2)
			}

			originLbl := e.Origin
			if e.Local || originLbl == "" {
				originLbl = i18n.T("common.local")
			}
			srcLbl := e.SourceApp
			if srcLbl == clipboard.SourceHandoff {
				srcLbl = i18n.T("clip.source_handoff")
			}
			parts := make([]string, 0, 5)
			if e.Pinned {
				parts = append(parts, i18n.T("clip.pinned_tag"))
			}
			parts = append(parts, originLbl)
			if srcLbl != "" {
				parts = append(parts, srcLbl)
			}
			parts = append(parts, fmtBytes(int64(e.Size)), formatRelativeTime(e.Timestamp))
			ui.Text(c, strings.Join(parts, " · ")).FontSize(11).TextColor(pal.muted)
		})

		ui.Row(c).Gap(8).AlignItems(ui.Center).Shrink(0).Children(func() {
			if e.Pinned {
				ui.Icon(c, iconPin).Width(13).Height(13).TextColor(pal.primary)
			}
			if shortMs, fullTip := formatClipTimingCompact(e); shortMs != "" {
				ui.Box(c.Key("clip-ms-"+e.ID)).Padding(2, 6).Radius(5).Background(pal.sidebarBg).Tooltip(fullTip).Children(func() {
					ui.Text(c, shortMs).FontSize(10).FontFeatures("tnum").TextColor(pal.muted)
				})
			}
		})
	})
}

func formatClipTimingCompact(e clipboard.HistoryEntry) (string, string) {
	t := e.Timing
	if !t.HasData() {
		return "", ""
	}
	full := formatClipTiming(e)
	if e.Local {
		if t.PushRTTMs > 0 {
			return fmt.Sprintf("%dms", t.PushRTTMs), full
		}
		return fmt.Sprintf("%dms", t.ReadMs+t.EncodeMs), full
	}
	return fmt.Sprintf("%dms", t.TotalMs()), full
}

func clipTextPreview(s string, maxRunes int) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	r := []rune(s)
	if len(r) > maxRunes {
		return string(r[:maxRunes]) + "…"
	}
	return s
}

func formatClipTiming(e clipboard.HistoryEntry) string {
	t := e.Timing
	if !t.HasData() {
		return ""
	}
	var parts []string
	if e.Local {
		parts = append(parts, i18n.Tf("clip.t_read", t.ReadMs))
		if t.PeersMs > 0 {
			parts = append(parts, i18n.Tf("clip.t_peers", t.PeersMs))
		}
		parts = append(parts, i18n.Tf("clip.t_enc", t.EncodeMs))
		if t.PushRTTMs > 0 {
			parts = append(parts, i18n.Tf("clip.t_rtt", t.PushRTTMs))
		}
		return i18n.Tf("clip.timing_local", strings.Join(parts, " · "))
	}
	parts = append(parts, i18n.Tf("clip.t_peer_read", t.ReadMs))
	if t.PeersMs > 0 {
		parts = append(parts, i18n.Tf("clip.t_peers", t.PeersMs))
	}
	parts = append(parts, i18n.Tf("clip.t_enc", t.EncodeMs))
	parts = append(parts, i18n.Tf("clip.t_recv", t.RecvMs))
	parts = append(parts, i18n.Tf("clip.t_write", t.WriteMs))
	return i18n.Tf("clip.timing_remote", t.TotalMs(), strings.Join(parts, " · "))
}

func formatRelativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < 10*time.Second:
		return i18n.T("time.just_now")
	case d < time.Minute:
		return i18n.Tf("time.sec_ago", int(d.Seconds()))
	case d < time.Hour:
		return i18n.Tf("time.min_ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return i18n.Tf("time.hour_ago", int(d.Hours()))
	default:
		return t.Local().Format("01-02 15:04")
	}
}
