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
)

func (a *desktopApp) setClipboardEnabled(on bool) {
	a.clipCfg.Enabled = on
	if a.clipSync != nil {
		a.clipSync.UpdateConfig(a.ctx, a.clipCfg)
	}
	if on {
		if a.clipCfg.EffectiveMode() == config.ClipboardModeManual {
			a.statusText = "已开启剪贴板同步（手动推送模式）"
		} else {
			a.statusText = "已开启剪贴板自动同步"
		}
	} else {
		a.statusText = "已关闭剪贴板同步"
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = "保存配置失败：" + err.Error()
	}
	a.invalidate()
}

func (a *desktopApp) setClipboardMode(mode string) {
	a.clipCfg.Mode = mode
	if a.clipSync != nil {
		a.clipSync.UpdateConfig(a.ctx, a.clipCfg)
	}
	if mode == config.ClipboardModeManual {
		a.statusText = "剪贴板同步已切换为：手动推送模式"
	} else {
		a.statusText = "剪贴板同步已切换为：自动同步模式"
	}
	if err := a.saveConfig(); err != nil {
		a.statusText = "保存配置失败：" + err.Error()
	}
	a.invalidate()
}

func (a *desktopApp) setClipboardMaxImageMB(mb int) {
	a.clipCfg.MaxImageMB = mb
	if a.clipSync != nil {
		a.clipSync.UpdateConfig(a.ctx, a.clipCfg)
	}
	a.statusText = fmt.Sprintf("剪贴板图片大小上限已设为 %d MB", mb)
	if err := a.saveConfig(); err != nil {
		a.statusText = "保存配置失败：" + err.Error()
	}
	a.invalidate()
}

func (a *desktopApp) onClipboardEvent(ev clipboard.SyncEvent) {
	if a.clipSync != nil {
		a.clipHistory = a.clipSync.History()
	}
	kindLabel := "文字"
	if ev.Type == clipboard.TypeImage {
		kindLabel = "图片"
	}
	switch ev.Kind {
	case "received":
		a.statusText = fmt.Sprintf("已同步来自 %s 的%s (%s)", ev.Origin, kindLabel, fmtBytes(int64(ev.Size)))
	case "pushed":
		if len(ev.SentPeers) > 0 {
			a.statusText = fmt.Sprintf("已推送%s (%s) 到 %d 台设备", kindLabel, fmtBytes(int64(ev.Size)), len(ev.SentPeers))
		}
	}
	a.invalidate()
}

func (a *desktopApp) pushClipboardAsync() {
	if a.clipPushing {
		return
	}
	if a.clipSync == nil || !clipboard.Supported() {
		a.statusText = "当前平台或 Tailscale 状态不支持剪贴板推送"
		a.invalidate()
		return
	}
	a.clipPushing = true
	a.statusText = "正在推送剪贴板到在线设备…"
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
				kind := "文字"
				if res.Item.Type == clipboard.TypeImage {
					kind = "图片"
				}
				a.statusText = fmt.Sprintf("已推送%s (%s) 到 %s", kind, fmtBytes(int64(len(res.Item.Data))), strings.Join(res.SentPeers, ", "))
			case err == nil:
				a.statusText = "未找到开启剪贴板同步的在线设备"
			case errors.Is(err, clipboard.ErrSensitive):
				a.statusText = "已跳过敏感内容（检测到密码管理器保护标记）"
			case errors.Is(err, clipboard.ErrTooLarge):
				a.statusText = fmt.Sprintf("剪贴板图片超过 %d MB 上限，未推送", a.clipCfg.EffectiveMaxImageMB())
			case errors.Is(err, clipboard.ErrEmpty):
				a.statusText = "当前剪贴板为空或不包含可同步的文字/图片"
			default:
				a.statusText = "推送剪贴板失败：" + err.Error()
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
		a.statusText = "写回剪贴板失败：" + err.Error()
		a.invalidate()
		return
	}
	a.clipHistory = a.clipSync.History()
	kind := "文字"
	if entry.Type == clipboard.TypeImage {
		kind = "图片"
	}
	a.statusText = fmt.Sprintf("已将%s (%s) 写回本机剪贴板，可直接粘贴", kind, fmtBytes(int64(entry.Size)))
	a.invalidate()
}

func (a *desktopApp) pushClipboardHistoryAsync(id string) {
	if a.clipSync == nil || a.clipPushing {
		return
	}
	a.clipPushing = true
	a.statusText = "正在推送选中的历史剪贴板…"
	a.invalidate()

	go func() {
		res, err := a.clipSync.PushHistory(a.ctx, id)
		mygo.RunOnMain(func() {
			a.clipPushing = false
			if a.clipSync != nil {
				a.clipHistory = a.clipSync.History()
			}
			if err != nil {
				a.statusText = "推送失败：" + err.Error()
			} else if len(res.SentPeers) == 0 {
				a.statusText = "已写回本机，但没有在线设备接收推送"
			} else {
				a.statusText = fmt.Sprintf("已写回本机并推送到 %s", strings.Join(res.SentPeers, ", "))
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
	// Cap thumbnail cache size so memory stays bounded.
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
			ui.Text(c, "剪贴板").FontSize(15).Bold().TextColor(pal.text)

			if clipboard.Supported() {
				enabled := a.clipCfg.Enabled
				if ui.Switch(c.Key("clip-hdr-enabled"), &enabled).Changed() {
					a.setClipboardEnabled(enabled)
				}
				if a.clipCfg.Enabled {
					mode := a.clipCfg.EffectiveMode()
					ui.Row(c).Padding(2).Radius(8).Background(pal.sidebarBg).Gap(2).Children(func() {
						a.renderModeChip(c, "clip-mode-auto", "自动", mode == config.ClipboardModeAuto, pal, func() {
							a.setClipboardMode(config.ClipboardModeAuto)
						})
						a.renderModeChip(c, "clip-mode-manual", "手动", mode == config.ClipboardModeManual, pal, func() {
							a.setClipboardMode(config.ClipboardModeManual)
						})
					})
				}
			} else {
				ui.Text(c, "当前平台不支持").FontSize(11).TextColor(pal.warn)
			}

			ui.Spacer(c)

			pushLbl := "推送当前"
			if a.clipPushing {
				pushLbl = "推送中…"
			}
			a.renderPillButton(c, "clip-hdr-push", iconSend, pushLbl, false, a.clipPushing || !clipboard.Supported(), pal, a.pushClipboardAsync)
			a.renderGhostIconButton(c, "clip-hdr-clear", iconTrash, "清空历史", false, len(a.clipHistory) == 0, pal, func() {
				if a.clipSync != nil {
					a.clipSync.ClearHistory()
					a.clipHistory = nil
					a.clipThumbs = map[string]*ui.Bitmap{}
					a.statusText = "已清空剪贴板历史"
				}
			})
		})
		ui.Divider(c)

		// Compact search & filter strip
		ui.Row(c).FillWidth().Padding(8, 20).AlignItems(ui.Center).Gap(8).Background(pal.mainBg).Children(func() {
			ui.TextInput(c.Key("clip-search-input"), &a.clipSearch).Grow(1).MinWidth(140).Placeholder("搜索历史…")
			filters := []struct {
				id    string
				label string
			}{
				{"", "全部"},
				{string(clipboard.TypeText), "文字"},
				{string(clipboard.TypeImage), "图片"},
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
							ui.Text(c, "剪贴板同步已关闭").FontSize(14).Bold().TextColor(pal.text)
							ui.Text(c, "打开顶部开关即可自动同步文字与图片").FontSize(12).TextColor(pal.muted)
						} else if len(a.clipHistory) == 0 {
							ui.Text(c, "暂无历史记录").FontSize(14).Bold().TextColor(pal.text)
							ui.Text(c, "复制文字或图片后会自动出现在这里").FontSize(12).TextColor(pal.muted)
						} else {
							ui.Text(c, "没有匹配的记录").FontSize(13).TextColor(pal.muted)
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
			ui.Text(c, "点击任意行写回本机剪贴板").FontSize(11).TextColor(pal.muted).Shrink(0)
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
	row.Children(func() {
		// Left visual anchor: pinned indicator or image thumbnail
		if e.Type == clipboard.TypeImage {
			if bmp := a.thumbForClip(e); bmp != nil {
				ui.Image(c, bmp).Width(52).Height(40).Radius(6)
			} else {
				ui.Box(c).Width(52).Height(40).Radius(6).Center().Background(pal.sidebarBg).Children(func() {
					ui.Icon(c, iconImage).Width(18).Height(18).TextColor(pal.muted)
				})
			}
		} else if e.Pinned {
			ui.Icon(c, iconPin).Width(14).Height(14).TextColor(pal.primary)
		}

		// Middle: clean 2-line content + metadata
		ui.Column(c).Grow(1).MinWidth(0).Gap(3).Children(func() {
			if e.Type == clipboard.TypeImage {
				dim := "PNG 图片"
				if e.Width > 0 && e.Height > 0 {
					dim = fmt.Sprintf("PNG 图片 · %d × %d", e.Width, e.Height)
				}
				ui.Text(c, dim).FontSize(13).Bold().TextColor(pal.text)
			} else {
				preview := clipTextPreview(string(e.Data), 160)
				ui.Text(c, preview).FontSize(13).TextColor(pal.text).Wrap().MaxLines(2)
			}

			originLbl := e.Origin
			if e.Local || originLbl == "" {
				originLbl = "本机"
			}
			meta := fmt.Sprintf("%s · %s · %s", originLbl, fmtBytes(int64(e.Size)), formatRelativeTime(e.Timestamp))
			if e.Pinned {
				meta = "已置顶 · " + meta
			}
			ui.Text(c, meta).FontSize(11).TextColor(pal.muted)
		})

		// Right: compact latency tag (hover tooltip for breakdown) + frameless ghost actions
		ui.Row(c).Gap(4).AlignItems(ui.Center).Shrink(0).Children(func() {
			if shortMs, fullTip := formatClipTimingCompact(e); shortMs != "" {
				ui.Box(c.Key("clip-ms-"+e.ID)).Padding(2, 6).Radius(5).Background(pal.sidebarBg).Tooltip(fullTip).Children(func() {
					ui.Text(c, shortMs).FontSize(10).FontFeatures("tnum").TextColor(pal.muted)
				})
			}
			pinTip := "置顶（不被上限淘汰）"
			if e.Pinned {
				pinTip = "取消置顶"
			}
			a.renderGhostIconButton(c, "clip-pin-"+e.ID, iconPin, pinTip, e.Pinned, false, pal, func() {
				if a.clipSync != nil {
					if pinned, ok := a.clipSync.TogglePinHistory(e.ID); ok {
						a.clipHistory = a.clipSync.History()
						if pinned {
							a.statusText = "已置顶该条剪贴板记录"
						} else {
							a.statusText = "已取消置顶"
						}
					}
				}
			})
			a.renderGhostIconButton(c, "clip-use-"+e.ID, iconCopy, "复制到本机", false, false, pal, func() {
				a.useClipboardHistory(e.ID)
			})
			a.renderGhostIconButton(c, "clip-push-"+e.ID, iconSend, "推送到其他设备", false, a.clipPushing, pal, func() {
				a.pushClipboardHistoryAsync(e.ID)
			})
			a.renderGhostIconButton(c, "clip-del-"+e.ID, iconTrash, "删除", false, false, pal, func() {
				if a.clipSync != nil {
					a.clipSync.DeleteHistory(e.ID)
					a.clipHistory = a.clipSync.History()
				}
			})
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
		parts = append(parts, fmt.Sprintf("读取 %dms", t.ReadMs))
		if t.PeersMs > 0 {
			parts = append(parts, fmt.Sprintf("查设备 %dms", t.PeersMs))
		}
		parts = append(parts, fmt.Sprintf("编码 %dms", t.EncodeMs))
		if t.PushRTTMs > 0 {
			parts = append(parts, fmt.Sprintf("推送RTT %dms", t.PushRTTMs))
		}
		return "耗时：" + strings.Join(parts, " · ")
	}
	// Remote received entry: show full end-to-end breakdown.
	parts = append(parts, fmt.Sprintf("对端读/转 %dms", t.ReadMs))
	if t.PeersMs > 0 {
		parts = append(parts, fmt.Sprintf("查设备 %dms", t.PeersMs))
	}
	parts = append(parts, fmt.Sprintf("编码 %dms", t.EncodeMs))
	parts = append(parts, fmt.Sprintf("传输解码 %dms", t.RecvMs))
	parts = append(parts, fmt.Sprintf("本机写入 %dms", t.WriteMs))
	return fmt.Sprintf("总耗时 %dms（%s）", t.TotalMs(), strings.Join(parts, " · "))
}

func formatRelativeTime(t time.Time) string {
	d := time.Since(t)
	switch {
	case d < 10*time.Second:
		return "刚刚"
	case d < time.Minute:
		return fmt.Sprintf("%d 秒前", int(d.Seconds()))
	case d < time.Hour:
		return fmt.Sprintf("%d 分钟前", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf("%d 小时前", int(d.Hours()))
	default:
		return t.Local().Format("01-02 15:04")
	}
}
