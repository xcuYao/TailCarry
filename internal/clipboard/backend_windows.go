//go:build windows

package clipboard

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/image/bmp"
)

const (
	cfDIB         = 8
	cfUnicodeText = 13
	cfHDROP       = 15
	cfDIBV5       = 17
	gmemMoveable  = 0x0002
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")

	procOpenClipboard              = user32.NewProc("OpenClipboard")
	procCloseClipboard             = user32.NewProc("CloseClipboard")
	procEmptyClipboard             = user32.NewProc("EmptyClipboard")
	procGetClipboardData           = user32.NewProc("GetClipboardData")
	procSetClipboardData           = user32.NewProc("SetClipboardData")
	procIsClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")
	procGetClipboardSequenceNumber = user32.NewProc("GetClipboardSequenceNumber")
	procRegisterClipboardFormatW   = user32.NewProc("RegisterClipboardFormatW")
	procGetClipboardOwner          = user32.NewProc("GetClipboardOwner")
	procGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")

	procGlobalAlloc               = kernel32.NewProc("GlobalAlloc")
	procGlobalLock                = kernel32.NewProc("GlobalLock")
	procGlobalUnlock              = kernel32.NewProc("GlobalUnlock")
	procGlobalSize                = kernel32.NewProc("GlobalSize")
	procGlobalFree                = kernel32.NewProc("GlobalFree")
	procOpenProcess               = kernel32.NewProc("OpenProcess")
	procCloseHandle               = kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageName = kernel32.NewProc("QueryFullProcessImageNameW")

	procDragQueryFileW = shell32.NewProc("DragQueryFileW")
)

var (
	winFmtOnce       sync.Once
	fmtPNG           uintptr
	fmtExcludeMon    uintptr
	fmtViewerIgnore  uintptr
	fmtCanIncludeHis uintptr
)

func initWinFormats() {
	winFmtOnce.Do(func() {
		fmtPNG = registerFormat("PNG")
		fmtExcludeMon = registerFormat("ExcludeClipboardContentFromMonitorProcessing")
		fmtViewerIgnore = registerFormat("Clipboard Viewer Ignore")
		fmtCanIncludeHis = registerFormat("CanIncludeInClipboardHistory")
	})
}

func registerFormat(name string) uintptr {
	p, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0
	}
	r, _, _ := procRegisterClipboardFormatW.Call(uintptr(unsafe.Pointer(p)))
	return r
}

func isFormatAvailable(fmtID uintptr) bool {
	if fmtID == 0 {
		return false
	}
	r, _, _ := procIsClipboardFormatAvailable.Call(fmtID)
	return r != 0
}

type windowsBackend struct {
	mu sync.Mutex
}

// NewBackend returns the Windows zero-CGO Win32 syscall backend.
func NewBackend() Backend {
	initWinFormats()
	return &windowsBackend{}
}

func (b *windowsBackend) Supported() bool {
	return true
}

func (b *windowsBackend) ChangeCount() uint64 {
	r, _, _ := procGetClipboardSequenceNumber.Call()
	return uint64(r)
}

func (b *windowsBackend) Read(maxImageBytes int64) (Item, error) {
	initWinFormats()
	b.mu.Lock()
	defer b.mu.Unlock()

	r, _, _ := procOpenClipboard.Call(0)
	if r == 0 {
		return Item{}, ErrBusy
	}
	defer procCloseClipboard.Call()

	// Sensitive / password manager content detection.
	if isFormatAvailable(fmtExcludeMon) || isFormatAvailable(fmtViewerIgnore) {
		return Item{}, ErrSensitive
	}
	if isFormatAvailable(fmtCanIncludeHis) {
		if raw := readGlobalBytes(fmtCanIncludeHis); len(raw) >= 4 {
			if binary.LittleEndian.Uint32(raw[:4]) == 0 {
				return Item{}, ErrSensitive
			}
		}
	}

	srcApp := detectWindowsSourceApp()

	// 1. Registered PNG format (lossless, preserves transparency).
	if isFormatAvailable(fmtPNG) {
		if raw := readGlobalBytes(fmtPNG); len(raw) > 0 {
			if maxImageBytes > 0 && int64(len(raw)) > maxImageBytes {
				return Item{}, ErrTooLarge
			}
			return Item{Type: TypeImage, Data: raw, SourceApp: srcApp}, nil
		}
	}

	// 2. CF_DIBV5 / CF_DIB (covers screenshots & synthesized CF_BITMAP).
	if isFormatAvailable(cfDIBV5) {
		if raw := readGlobalBytes(cfDIBV5); len(raw) > 0 {
			if pngBytes, err := dibToPNG(raw, maxImageBytes); err == nil {
				return Item{Type: TypeImage, Data: pngBytes, SourceApp: srcApp}, nil
			} else if err == ErrTooLarge {
				return Item{}, ErrTooLarge
			}
		}
	}
	if isFormatAvailable(cfDIB) {
		if raw := readGlobalBytes(cfDIB); len(raw) > 0 {
			if pngBytes, err := dibToPNG(raw, maxImageBytes); err == nil {
				return Item{Type: TypeImage, Data: pngBytes, SourceApp: srcApp}, nil
			} else if err == ErrTooLarge {
				return Item{}, ErrTooLarge
			}
		}
	}

	// 3. CF_HDROP (Explorer right-click Copy on an image file).
	if isFormatAvailable(cfHDROP) {
		hDrop, _, _ := procGetClipboardData.Call(cfHDROP)
		if hDrop != 0 {
			count, _, _ := procDragQueryFileW.Call(hDrop, 0xFFFFFFFF, 0, 0)
			if count == 1 {
				nChars, _, _ := procDragQueryFileW.Call(hDrop, 0, 0, 0)
				if nChars > 0 {
					buf := make([]uint16, nChars+1)
					procDragQueryFileW.Call(hDrop, 0, uintptr(unsafe.Pointer(&buf[0])), nChars+1)
					path := syscall.UTF16ToString(buf)
					if path != "" {
						pngBytes, err := readImageFileAsPNG(path, maxImageBytes)
						if err != nil {
							return Item{}, err
						}
						return Item{Type: TypeImage, Data: pngBytes, SourceApp: srcApp}, nil
					}
				}
			}
		}
		return Item{}, ErrEmpty
	}

	// 4. UTF-16LE Unicode text.
	if isFormatAvailable(cfUnicodeText) {
		if raw := readGlobalBytes(cfUnicodeText); len(raw) >= 2 {
			u16 := make([]uint16, len(raw)/2)
			for i := range u16 {
				u16[i] = binary.LittleEndian.Uint16(raw[i*2:])
			}
			// Trim at first null terminator.
			for i, v := range u16 {
				if v == 0 {
					u16 = u16[:i]
					break
				}
			}
			if len(u16) > 0 {
				return Item{Type: TypeText, Data: []byte(string(utf16.Decode(u16))), SourceApp: srcApp}, nil
			}
		}
	}

	return Item{}, ErrEmpty
}

func detectWindowsSourceApp() string {
	hwnd, _, _ := procGetClipboardOwner.Call()
	if hwnd == 0 {
		return ""
	}
	var pid uint32
	procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return ""
	}
	const processQueryLimitedInformation = 0x1000
	hProc, _, _ := procOpenProcess.Call(processQueryLimitedInformation, 0, uintptr(pid))
	if hProc == 0 {
		return ""
	}
	defer procCloseHandle.Call(hProc)

	buf := make([]uint16, 512)
	size := uint32(len(buf))
	r, _, _ := procQueryFullProcessImageName.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
	if r == 0 || size == 0 {
		return ""
	}
	base := filepath.Base(syscall.UTF16ToString(buf[:size]))
	return strings.TrimSuffix(base, filepath.Ext(base))
}

func (b *windowsBackend) Write(it Item) error {
	initWinFormats()
	b.mu.Lock()
	defer b.mu.Unlock()

	r, _, _ := procOpenClipboard.Call(0)
	if r == 0 {
		return ErrBusy
	}
	defer procCloseClipboard.Call()

	if empty, _, _ := procEmptyClipboard.Call(); empty == 0 {
		return ErrBusy
	}

	switch it.Type {
	case TypeText:
		u16 := utf16.Encode([]rune(string(it.Data)))
		u16 = append(u16, 0)
		raw := make([]byte, len(u16)*2)
		for i, v := range u16 {
			binary.LittleEndian.PutUint16(raw[i*2:], v)
		}
		return setGlobalBytes(cfUnicodeText, raw)

	case TypeImage:
		// Provide both PNG (for modern apps) and CF_DIB (for legacy apps like Paint/Office/WeChat).
		var pngErr error
		if fmtPNG != 0 {
			pngErr = setGlobalBytes(fmtPNG, it.Data)
		}
		dib, err := pngToDIB(it.Data)
		if err != nil {
			if pngErr != nil {
				return pngErr
			}
			return err
		}
		if err := setGlobalBytes(cfDIB, dib); err != nil {
			return err
		}
		return pngErr

	default:
		return ErrInvalid
	}
}

func readGlobalBytes(fmtID uintptr) []byte {
	hMem, _, _ := procGetClipboardData.Call(fmtID)
	if hMem == 0 {
		return nil
	}
	size, _, _ := procGlobalSize.Call(hMem)
	if size == 0 {
		return nil
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		return nil
	}
	defer procGlobalUnlock.Call(hMem)
	out := make([]byte, size)
	copy(out, unsafe.Slice((*byte)(unsafe.Pointer(ptr)), size))
	return out
}

func setGlobalBytes(fmtID uintptr, data []byte) error {
	if len(data) == 0 {
		return ErrInvalid
	}
	hMem, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if hMem == 0 {
		return ErrBusy
	}
	ptr, _, _ := procGlobalLock.Call(hMem)
	if ptr == 0 {
		procGlobalFree.Call(hMem)
		return ErrBusy
	}
	copy(unsafe.Slice((*byte)(unsafe.Pointer(ptr)), len(data)), data)
	procGlobalUnlock.Call(hMem)

	if r, _, _ := procSetClipboardData.Call(fmtID, hMem); r == 0 {
		procGlobalFree.Call(hMem)
		return ErrBusy
	}
	// Ownership of hMem transfers to the OS once SetClipboardData succeeds.
	return nil
}

// dibToPNG converts a Windows CF_DIB / CF_DIBV5 memory block into PNG bytes.
func dibToPNG(dib []byte, maxImageBytes int64) ([]byte, error) {
	if len(dib) < 40 {
		return nil, fmt.Errorf("dib too short: %d", len(dib))
	}
	headerSize := int(binary.LittleEndian.Uint32(dib[0:4]))
	width := int(int32(binary.LittleEndian.Uint32(dib[4:8])))
	height := int(int32(binary.LittleEndian.Uint32(dib[8:12])))
	bitCount := int(binary.LittleEndian.Uint16(dib[14:16]))
	compression := binary.LittleEndian.Uint32(dib[16:20])
	clrUsed := int(binary.LittleEndian.Uint32(dib[32:36]))

	if width <= 0 || height == 0 || headerSize < 40 || headerSize > len(dib) {
		return nil, fmt.Errorf("invalid dib header")
	}

	// Fast path for 32-bit BI_RGB (0) or BI_BITFIELDS (3): preserves alpha cleanly.
	if bitCount == 32 && (compression == 0 || compression == 3) {
		topDown := height < 0
		absH := height
		if absH < 0 {
			absH = -absH
		}
		pixelOffset := headerSize
		if compression == 3 && headerSize == 40 {
			pixelOffset += 12 // 3 DWORD color masks after BITMAPINFOHEADER
		}
		need := pixelOffset + width*absH*4
		if need <= len(dib) {
			img := image.NewNRGBA(image.Rect(0, 0, width, absH))
			hasNonZeroAlpha := false
			for y := 0; y < absH; y++ {
				srcY := absH - 1 - y
				if topDown {
					srcY = y
				}
				srcRow := dib[pixelOffset+srcY*width*4:]
				dstRow := img.Pix[y*img.Stride:]
				for x := 0; x < width; x++ {
					b := srcRow[x*4+0]
					g := srcRow[x*4+1]
					r := srcRow[x*4+2]
					a := srcRow[x*4+3]
					if a != 0 {
						hasNonZeroAlpha = true
					}
					dstRow[x*4+0] = r
					dstRow[x*4+1] = g
					dstRow[x*4+2] = b
					dstRow[x*4+3] = a
				}
			}
			// Many Windows apps leave alpha=0 in opaque 32-bit DIBs.
			if !hasNonZeroAlpha {
				for i := 3; i < len(img.Pix); i += 4 {
					img.Pix[i] = 255
				}
			}
			out, err := encodeImageToPNG(img)
			if err != nil {
				return nil, err
			}
			if maxImageBytes > 0 && int64(len(out)) > maxImageBytes {
				return nil, ErrTooLarge
			}
			return out, nil
		}
	}

	// General path: wrap DIB with a 14-byte BITMAPFILEHEADER and decode via x/image/bmp.
	paletteBytes := 0
	if clrUsed > 0 {
		paletteBytes = clrUsed * 4
	} else if bitCount <= 8 {
		paletteBytes = (1 << uint(bitCount)) * 4
	} else if compression == 3 && headerSize == 40 {
		paletteBytes = 12
	}
	bfOffBits := uint32(14 + headerSize + paletteBytes)
	bfSize := uint32(14 + len(dib))

	var fileBuf bytes.Buffer
	fileBuf.Grow(int(bfSize))
	fileBuf.Write([]byte{'B', 'M'})
	_ = binary.Write(&fileBuf, binary.LittleEndian, bfSize)
	_ = binary.Write(&fileBuf, binary.LittleEndian, uint32(0))
	_ = binary.Write(&fileBuf, binary.LittleEndian, bfOffBits)
	fileBuf.Write(dib)

	img, err := bmp.Decode(&fileBuf)
	if err != nil {
		return nil, err
	}
	out, err := encodeImageToPNG(img)
	if err != nil {
		return nil, err
	}
	if maxImageBytes > 0 && int64(len(out)) > maxImageBytes {
		return nil, ErrTooLarge
	}
	return out, nil
}

// pngToDIB converts PNG bytes into a 32-bit bottom-up BGRA BITMAPINFOHEADER DIB.
func pngToDIB(pngBytes []byte) ([]byte, error) {
	img, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		return nil, err
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return nil, ErrInvalid
	}

	const headerSize = 40
	pixelBytes := w * h * 4
	dib := make([]byte, headerSize+pixelBytes)
	binary.LittleEndian.PutUint32(dib[0:4], headerSize)
	binary.LittleEndian.PutUint32(dib[4:8], uint32(int32(w)))
	binary.LittleEndian.PutUint32(dib[8:12], uint32(int32(h))) // positive = bottom-up
	binary.LittleEndian.PutUint16(dib[12:14], 1)               // planes
	binary.LittleEndian.PutUint16(dib[14:16], 32)              // 32-bit BGRA
	binary.LittleEndian.PutUint32(dib[16:20], 0)               // BI_RGB
	binary.LittleEndian.PutUint32(dib[20:24], uint32(pixelBytes))

	dst := dib[headerSize:]
	for y := 0; y < h; y++ {
		dstRow := dst[(h-1-y)*w*4:]
		for x := 0; x < w; x++ {
			r, g, b, a := img.At(bounds.Min.X+x, bounds.Min.Y+y).RGBA()
			dstRow[x*4+0] = uint8(b >> 8)
			dstRow[x*4+1] = uint8(g >> 8)
			dstRow[x*4+2] = uint8(r >> 8)
			dstRow[x*4+3] = uint8(a >> 8)
		}
	}
	return dib, nil
}
