package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"tailcarry/internal/events"
	"tailcarry/internal/tsclient"
)

func (a *desktopApp) sendFilesAsync(paths []string) {
	peer, ok := a.selectedPeer()
	if !ok {
		a.statusText = "请先选择一台目标设备"
		a.invalidate()
		return
	}
	if a.sending {
		a.statusText = "正在传输其他文件，请稍候…"
		a.invalidate()
		return
	}

	var files []struct {
		path string
		name string
		size int64
	}
	for _, p := range paths {
		st, err := os.Stat(p)
		if err != nil || st.IsDir() {
			continue
		}
		files = append(files, struct {
			path string
			name string
			size int64
		}{path: p, name: filepath.Base(p), size: st.Size()})
	}
	if len(files) == 0 {
		a.statusText = "未找到可发送的文件（暂不支持直接发送文件夹）"
		a.invalidate()
		return
	}

	a.sending = true
	a.statusText = fmt.Sprintf("正在发送 %d 个文件给 %s…", len(files), peer.Name)
	a.invalidate()

	go func(target tsclient.Peer) {
		var errs []string
		for _, f := range files {
			if err := a.sendOneFilePath(target, f.path, f.name, f.size); err != nil {
				errs = append(errs, fmt.Sprintf("%s: %v", f.name, err))
			}
		}
		mygo.RunOnMain(func() {
			a.sending = false
			if len(errs) > 0 {
				a.statusText = "部分发送失败：" + strings.Join(errs, "；")
			} else {
				a.statusText = fmt.Sprintf("已发送 %d 个文件给 %s", len(files), target.Name)
			}
			a.invalidate()
		})
	}(peer.Peer)
}

func (a *desktopApp) sendOneFilePath(target tsclient.Peer, path, name string, size int64) error {
	trID := events.NewID()
	mygo.RunOnMain(func() {
		a.transfers = append(a.transfers, &transferState{
			ID: trID, Peer: target.Name, FileName: name, Total: size,
		})
		a.invalidate()
	})
	defer mygo.RunOnMain(func() {
		next := a.transfers[:0]
		for _, tr := range a.transfers {
			if tr.ID != trID {
				next = append(next, tr)
			}
		}
		a.transfers = next
		a.invalidate()
	})

	prog := func(sent, tot int64) {
		mygo.RunOnMain(func() {
			for _, tr := range a.transfers {
				if tr.ID == trID {
					tr.Sent = sent
					tr.Total = tot
					break
				}
			}
			a.invalidate()
		})
	}

	saved, err := a.snd.SendFile(a.ctx, target, path, prog)
	if err != nil {
		return err
	}
	_, _ = a.evLog.Add(events.Event{
		Dir: events.Out, Kind: events.KindFile,
		Peer: target.Name, PeerOS: target.OS,
		FileName: name, SavedAs: saved.Name, Size: saved.Size, SHA256: saved.SHA256,
	})
	return nil
}

func (a *desktopApp) pickAndSendFiles() {
	peer, ok := a.selectedPeer()
	if !ok {
		a.statusText = "当前没有可用的目标设备"
		a.invalidate()
		return
	}
	go func(targetName string) {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:   a.win,
			Title:    "选择要发送给 " + targetName + " 的文件",
			Multiple: true,
		})
		if err != nil || len(paths) == 0 {
			return
		}
		mygo.RunOnMain(func() {
			a.sendFilesAsync(paths)
		})
	}(peer.Name)
}

func (a *desktopApp) renderFilesPane(c *ui.Context, pal brandPalette) {
	dropOpts := transfer.DropOptions{
		Formats:    []transfer.Format{transfer.FileList},
		Operations: transfer.Copy,
	}
	pane := ui.Column(c.Key("files-drop-pane")).Grow(1).MinWidth(0).FillHeight().Clip().Background(pal.mainBg)
	_, dragOver := ui.DataDragOver(pane, dropOpts)
	if drop, ok := ui.DropData(pane, dropOpts); ok {
		if paths, err := drop.Data.Files(); err == nil && len(paths) > 0 {
			a.sendFilesAsync(paths)
		}
	}

	pane.Children(func() {
		peer, hasPeer := a.selectedPeer()

		// Header: Title + Target peer pills + Open Inbox
		ui.Row(c).FillWidth().MinWidth(0).Padding(12, 20).AlignItems(ui.Center).Gap(10).Children(func() {
			ui.Text(c, "传文件").FontSize(15).Bold().TextColor(pal.text)

			var selectable []peerItem
			for _, p := range a.peers {
				if p.Ready || p.Online {
					selectable = append(selectable, p)
				}
			}
			if len(selectable) > 0 {
				ui.Row(c).Gap(6).AlignItems(ui.Center).Children(func() {
					for _, p := range selectable {
						p := p
						active := p.Name == a.selected
						chip := ui.Row(c.Key("ft-peer-"+p.Name)).Padding(4, 10).Radius(7).Gap(6).AlignItems(ui.Center)
						if active {
							chip.Background(pal.soft)
						} else if chip.Hovered() {
							chip.Background(pal.cardBg)
						}
						if chip.Clicked() {
							a.selected = p.Name
						}
						chip.Children(func() {
							ui.Box(c).Width(7).Height(7).Radius(4).Background(peerDotColor(p, pal))
							lbl := p.Name
							if tag, _ := peerSpeedTag(p, a.pingResults[p.Name], pal); tag != "" {
								lbl = fmt.Sprintf("%s · %s", p.Name, tag)
							}
							fg := pal.muted
							if active {
								fg = pal.text
							}
							ui.Text(c, lbl).FontSize(12).Bold().TextColor(fg)
						})
					}
				})
			} else {
				ui.Text(c, "暂无在线设备").FontSize(12).TextColor(pal.muted)
			}

			ui.Spacer(c)
			a.renderPillButton(c, "ft-open-inbox", iconFolder, "打开收件箱", false, false, pal, func() {
				_ = mygo.Shell.OpenPath(a.inbox)
			})
		})
		ui.Divider(c)

		ui.Scroll(c.Key("files-scroll")).Grow(1).FillWidth().Children(func() {
			ui.Column(c).FillWidth().Children(func() {
				// 1. Clean understated drop zone
				ui.Box(c).FillWidth().Padding(16, 20, 14, 20).Children(func() {
					dropCard := ui.Column(c.Key("ft-drop-card")).FillWidth().Padding(22, 20).Radius(12).
						AlignItems(ui.Center).Gap(8)
					if dragOver {
						dropCard.Background(pal.primary.Alpha(0.08)).Border(1.5, pal.primary)
					} else {
						dropCard.Background(pal.cardBg).Border(1, pal.border)
					}
					dropCard.Children(func() {
						ui.Icon(c, iconFolder).Width(24).Height(24).TextColor(pal.muted)
						if hasPeer {
							ui.Textf(c, "拖入文件发送给 %s", peer.Name).FontSize(13).Bold().TextColor(pal.text)
						} else {
							ui.Text(c, "等待在线设备就绪").FontSize(13).Bold().TextColor(pal.text)
						}
						pickLbl := "选择文件…"
						if a.sending {
							pickLbl = "正在传输…"
						}
						a.renderPillButton(c, "ft-pick-files", iconPlus, pickLbl, true, !hasPeer || a.sending, pal, a.pickAndSendFiles)
					})
				})

				// 2. Active Transfers (clean inline strip)
				if len(a.transfers) > 0 {
					ui.Divider(c)
					ui.Column(c).FillWidth().Padding(12, 20).Gap(8).Background(pal.mainBg).Children(func() {
						for _, tr := range a.transfers {
							pct := 0.0
							if tr.Total > 0 {
								pct = float64(tr.Sent) / float64(tr.Total)
							}
							ui.Column(c).FillWidth().Gap(5).Children(func() {
								ui.Row(c).FillWidth().AlignItems(ui.Center).Children(func() {
									ui.Textf(c, "%s → %s", tr.FileName, tr.Peer).FontSize(12).Bold().TextColor(pal.text)
									ui.Spacer(c)
									ui.Textf(c, "%.0f%% · %s / %s", pct*100, fmtBytes(tr.Sent), fmtBytes(tr.Total)).
										FontSize(11).FontFeatures("tnum").TextColor(pal.muted)
								})
								ui.Progress(c.Key("ft-prog-"+tr.ID), pct).FillWidth()
							})
						}
					})
				}

				ui.Divider(c)

				// 3. Recent Records section header
				ui.Row(c).FillWidth().Padding(10, 20).AlignItems(ui.Center).Gap(6).Children(func() {
					ui.Text(c, "最近记录").FontSize(12).Bold().TextColor(pal.muted)
					ui.Spacer(c)
					filters := []struct {
						id    string
						label string
					}{
						{"", "全部"},
						{"in", "收到"},
						{"out", "发出"},
					}
					for _, f := range filters {
						f := f
						active := a.filesFilter == f.id
						btn := ui.Box(c.Key("ft-flt-"+f.id)).Padding(3, 9).Radius(6)
						if active {
							btn.Background(pal.soft)
						} else if btn.Hovered() {
							btn.Background(pal.cardBg)
						}
						if btn.Clicked() {
							a.filesFilter = f.id
						}
						btn.Children(func() {
							fg := pal.muted
							if active {
								fg = pal.text
							}
							ui.Text(c, f.label).FontSize(11).Bold().TextColor(fg)
						})
					}
				})
				ui.Divider(c)

				// Filter file events (newest first)
				var fileEvs []events.Event
				for i := len(a.history) - 1; i >= 0; i-- {
					ev := a.history[i]
					if ev.Kind != events.KindFile {
						continue
					}
					if a.filesFilter == "in" && ev.Dir != events.In {
						continue
					}
					if a.filesFilter == "out" && ev.Dir != events.Out {
						continue
					}
					fileEvs = append(fileEvs, ev)
				}

				if len(fileEvs) == 0 {
					ui.Column(c).FillWidth().Padding(40, 20).Gap(4).AlignItems(ui.Center).Children(func() {
						ui.Text(c, "暂无传输记录").FontSize(13).TextColor(pal.muted)
					})
				} else {
					for idx, ev := range fileEvs {
						if idx > 0 {
							ui.Divider(c)
						}
						a.renderFileRecordRow(c, ev, pal)
					}
				}
			})
		})

		// Slim footer status bar
		ui.Divider(c)
		ui.Row(c).FillWidth().MinWidth(0).Padding(5, 20, 6, 20).Gap(12).AlignItems(ui.Center).Background(pal.sidebarBg).Children(func() {
			ui.Text(c, singleLineSummary(a.statusText, 80)).FontSize(11).TextColor(pal.muted).Grow(1).MinWidth(0).SingleLine().MaxLines(1)
			ui.Textf(c, "收件箱：%s", singleLineSummary(a.inbox, 40)).FontSize(11).TextColor(pal.muted).Shrink(0)
		})
	})
}

func (a *desktopApp) renderFileRecordRow(c *ui.Context, ev events.Event, pal brandPalette) {
	isOut := ev.Dir == events.Out
	name := ev.SavedAs
	if name == "" {
		name = ev.FileName
	}
	ic := iconFile
	if isImageExt(name) {
		ic = iconImage
	}

	row := ui.Row(c.Key("frec-"+ev.ID)).FillWidth().Padding(11, 20).AlignItems(ui.Center).Gap(12)
	if row.Hovered() {
		row.Background(pal.cardBg)
	}
	if !isOut && ev.SavedAs != "" && row.Clicked() {
		mygo.Shell.ShowItemInFolder(filepath.Join(a.inbox, ev.SavedAs))
	}
	row.Children(func() {
		ui.Icon(c, ic).Width(17).Height(17).TextColor(pal.muted)
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c, name).FontSize(13).Bold().TextColor(pal.text).SingleLine().MaxLines(1)
			dirText := "← " + ev.Peer
			if isOut {
				dirText = "→ " + ev.Peer
			}
			meta := fmt.Sprintf("%s · %s · %s", dirText, fmtBytes(ev.Size), ev.Time.Local().Format("01-02 15:04"))
			if ev.Error != "" {
				meta += " · 失败: " + ev.Error
			}
			ui.Text(c, meta).FontSize(11).FontFeatures("tnum").TextColor(pal.muted).SingleLine().MaxLines(1)
		})
		if ev.Error != "" {
			ui.Text(c, "失败").FontSize(11).Bold().TextColor(pal.coral)
		} else if !isOut && ev.SavedAs != "" {
			revealLbl := "在文件夹中显示"
			if runtime.GOOS == "darwin" {
				revealLbl = "在 Finder 中显示"
			}
			link := ui.Box(c.Key("frec-show-"+ev.ID)).Padding(4, 8).Radius(6)
			if link.Hovered() {
				link.Background(pal.soft)
			}
			if link.Clicked() {
				mygo.Shell.ShowItemInFolder(filepath.Join(a.inbox, ev.SavedAs))
			}
			link.Children(func() {
				ui.Text(c, revealLbl).FontSize(11).TextColor(pal.primary)
			})
		} else {
			ui.Text(c, "已送达").FontSize(11).TextColor(pal.ok)
		}
	})
}
