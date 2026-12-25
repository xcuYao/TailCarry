//go:build darwin

package clipboard

import (
	"bytes"
	"fmt"
	"image"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/ebitengine/purego/objc"
)

type darwinBackend struct {
	mu sync.Mutex
}

// NewBackend returns the macOS zero-CGO NSPasteboard backend.
func NewBackend() Backend {
	return &darwinBackend{}
}

var (
	darwinInitOnce sync.Once
	darwinInitErr  error

	objcAutoreleasePoolPush func() uintptr
	objcAutoreleasePoolPop  func(uintptr)

	clsNSPasteboard     objc.Class
	clsNSString         objc.Class
	clsNSData           objc.Class
	clsNSURL            objc.Class
	clsNSBitmapImageRep objc.Class
	clsNSWorkspace      objc.Class

	selGeneralPasteboard                  objc.SEL
	selSharedWorkspace                    objc.SEL
	selFrontmostApplication               objc.SEL
	selLocalizedName                      objc.SEL
	selChangeCount                        objc.SEL
	selTypes                              objc.SEL
	selPasteboardItems                    objc.SEL
	selCount                              objc.SEL
	selObjectAtIndex                      objc.SEL
	selStringForType                      objc.SEL
	selDataForType                        objc.SEL
	selClearContents                      objc.SEL
	selSetStringForType                   objc.SEL
	selSetDataForType                     objc.SEL
	selStringWithUTF8String               objc.SEL
	selUTF8String                         objc.SEL
	selDataWithBytesLength                objc.SEL
	selBytes                              objc.SEL
	selLength                             objc.SEL
	selURLWithString                      objc.SEL
	selFilePathURL                        objc.SEL
	selPath                               objc.SEL
	selImageRepWithData                   objc.SEL
	selRepresentationUsingTypeProperties  objc.SEL
)

func initDarwin() error {
	darwinInitOnce.Do(func() {
		if _, err := purego.Dlopen("/System/Library/Frameworks/Foundation.framework/Foundation", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			darwinInitErr = fmt.Errorf("dlopen Foundation: %w", err)
			return
		}
		if _, err := purego.Dlopen("/System/Library/Frameworks/AppKit.framework/AppKit", purego.RTLD_GLOBAL|purego.RTLD_LAZY); err != nil {
			darwinInitErr = fmt.Errorf("dlopen AppKit: %w", err)
			return
		}
		libobjc, err := purego.Dlopen("/usr/lib/libobjc.A.dylib", purego.RTLD_GLOBAL|purego.RTLD_LAZY)
		if err != nil {
			darwinInitErr = fmt.Errorf("dlopen libobjc: %w", err)
			return
		}
		purego.RegisterLibFunc(&objcAutoreleasePoolPush, libobjc, "objc_autoreleasePoolPush")
		purego.RegisterLibFunc(&objcAutoreleasePoolPop, libobjc, "objc_autoreleasePoolPop")

		clsNSPasteboard = objc.GetClass("NSPasteboard")
		clsNSString = objc.GetClass("NSString")
		clsNSData = objc.GetClass("NSData")
		clsNSURL = objc.GetClass("NSURL")
		clsNSBitmapImageRep = objc.GetClass("NSBitmapImageRep")
		clsNSWorkspace = objc.GetClass("NSWorkspace")
		if clsNSPasteboard == 0 || clsNSString == 0 || clsNSData == 0 {
			darwinInitErr = fmt.Errorf("failed to resolve AppKit/Foundation Objective-C classes")
			return
		}

		selGeneralPasteboard = objc.RegisterName("generalPasteboard")
		selSharedWorkspace = objc.RegisterName("sharedWorkspace")
		selFrontmostApplication = objc.RegisterName("frontmostApplication")
		selLocalizedName = objc.RegisterName("localizedName")
		selChangeCount = objc.RegisterName("changeCount")
		selTypes = objc.RegisterName("types")
		selPasteboardItems = objc.RegisterName("pasteboardItems")
		selCount = objc.RegisterName("count")
		selObjectAtIndex = objc.RegisterName("objectAtIndex:")
		selStringForType = objc.RegisterName("stringForType:")
		selDataForType = objc.RegisterName("dataForType:")
		selClearContents = objc.RegisterName("clearContents")
		selSetStringForType = objc.RegisterName("setString:forType:")
		selSetDataForType = objc.RegisterName("setData:forType:")
		selStringWithUTF8String = objc.RegisterName("stringWithUTF8String:")
		selUTF8String = objc.RegisterName("UTF8String")
		selDataWithBytesLength = objc.RegisterName("dataWithBytes:length:")
		selBytes = objc.RegisterName("bytes")
		selLength = objc.RegisterName("length")
		selURLWithString = objc.RegisterName("URLWithString:")
		selFilePathURL = objc.RegisterName("filePathURL")
		selPath = objc.RegisterName("path")
		selImageRepWithData = objc.RegisterName("imageRepWithData:")
		selRepresentationUsingTypeProperties = objc.RegisterName("representationUsingType:properties:")
	})
	return darwinInitErr
}

func nsString(s string) objc.ID {
	b := make([]byte, len(s)+1)
	copy(b, s)
	id := objc.Send[objc.ID](objc.ID(clsNSString), selStringWithUTF8String, &b[0])
	runtime.KeepAlive(b)
	return id
}

func goString(nsStr objc.ID) string {
	if nsStr == 0 {
		return ""
	}
	ptr := objc.Send[unsafe.Pointer](nsStr, selUTF8String)
	if ptr == nil {
		return ""
	}
	// Scan for null terminator.
	n := 0
	for *(*byte)(unsafe.Add(ptr, n)) != 0 {
		n++
	}
	if n == 0 {
		return ""
	}
	return string(unsafe.Slice((*byte)(ptr), n))
}

func nsData(b []byte) objc.ID {
	if len(b) == 0 {
		return objc.Send[objc.ID](objc.ID(clsNSData), selDataWithBytesLength, unsafe.Pointer(nil), uint64(0))
	}
	id := objc.Send[objc.ID](objc.ID(clsNSData), selDataWithBytesLength, unsafe.Pointer(&b[0]), uint64(len(b)))
	runtime.KeepAlive(b)
	return id
}

func goBytes(data objc.ID) []byte {
	if data == 0 {
		return nil
	}
	length := objc.Send[uint64](data, selLength)
	if length == 0 {
		return nil
	}
	ptr := objc.Send[unsafe.Pointer](data, selBytes)
	if ptr == nil {
		return nil
	}
	out := make([]byte, length)
	copy(out, unsafe.Slice((*byte)(ptr), length))
	return out
}

func (b *darwinBackend) Supported() bool {
	return initDarwin() == nil
}

func (b *darwinBackend) ChangeCount() uint64 {
	if initDarwin() != nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)
	pb := objc.Send[objc.ID](objc.ID(clsNSPasteboard), selGeneralPasteboard)
	if pb == 0 {
		return 0
	}
	return uint64(objc.Send[int64](pb, selChangeCount))
}

func (b *darwinBackend) Read(maxImageBytes int64) (Item, error) {
	if err := initDarwin(); err != nil {
		return Item{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)

	pb := objc.Send[objc.ID](objc.ID(clsNSPasteboard), selGeneralPasteboard)
	if pb == 0 {
		return Item{}, ErrEmpty
	}

	typesArr := objc.Send[objc.ID](pb, selTypes)
	if typesArr == 0 {
		return Item{}, ErrEmpty
	}
	typeCount := objc.Send[uint64](typesArr, selCount)
	typeSet := make(map[string]bool, typeCount)
	for i := uint64(0); i < typeCount; i++ {
		elem := objc.Send[objc.ID](typesArr, selObjectAtIndex, i)
		t := goString(elem)
		if t != "" {
			typeSet[t] = true
		}
	}

	// Password manager / concealed content guard.
	if typeSet["org.nspasteboard.ConcealedType"] ||
		typeSet["org.nspasteboard.TransientType"] ||
		typeSet["org.nspasteboard.AutoGeneratedType"] {
		return Item{}, ErrSensitive
	}

	srcApp := detectDarwinSourceApp(typeSet)

	// File URL copy (e.g., Finder Copy): support single image file, skip non-image or multi-file
	// so Finder's low-res file icon TIFF is never accidentally synced.
	if typeSet["public.file-url"] {
		items := objc.Send[objc.ID](pb, selPasteboardItems)
		itemCount := uint64(0)
		if items != 0 {
			itemCount = objc.Send[uint64](items, selCount)
		}
		if itemCount == 1 {
			urlStr := objc.Send[objc.ID](pb, selStringForType, nsString("public.file-url"))
			if urlStr != 0 && clsNSURL != 0 {
				nsURL := objc.Send[objc.ID](objc.ID(clsNSURL), selURLWithString, urlStr)
				if nsURL != 0 {
					fileURL := objc.Send[objc.ID](nsURL, selFilePathURL)
					if fileURL != 0 {
						path := goString(objc.Send[objc.ID](fileURL, selPath))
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
		}
		return Item{}, ErrEmpty
	}

	// 1. Direct PNG (preserves full HiDPI pixel resolution without re-encoding).
	if typeSet["public.png"] {
		data := objc.Send[objc.ID](pb, selDataForType, nsString("public.png"))
		if raw := goBytes(data); len(raw) > 0 {
			if maxImageBytes > 0 && int64(len(raw)) > maxImageBytes {
				return Item{}, ErrTooLarge
			}
			return Item{Type: TypeImage, Data: raw, SourceApp: srcApp}, nil
		}
	}

	// 2. TIFF (macOS screenshots / Preview often place TIFF on pasteboard).
	if typeSet["public.tiff"] {
		tiffData := objc.Send[objc.ID](pb, selDataForType, nsString("public.tiff"))
		if tiffData != 0 {
			// Prefer native NSBitmapImageRep -> PNG (preserves Retina pixel dimensions and Display P3).
			var pngBytes []byte
			if clsNSBitmapImageRep != 0 {
				rep := objc.Send[objc.ID](objc.ID(clsNSBitmapImageRep), selImageRepWithData, tiffData)
				if rep != 0 {
					// NSBitmapImageFileTypePNG = 4
					pngObj := objc.Send[objc.ID](rep, selRepresentationUsingTypeProperties, uint64(4), objc.ID(0))
					pngBytes = goBytes(pngObj)
				}
			}
			// Fallback to Go TIFF decoder if NSBitmapImageRep returned empty.
			if len(pngBytes) == 0 {
				if raw := goBytes(tiffData); len(raw) > 0 {
					if img, _, err := image.Decode(bytes.NewReader(raw)); err == nil {
						pngBytes, _ = encodeImageToPNG(img)
					}
				}
			}
			if len(pngBytes) > 0 {
				if maxImageBytes > 0 && int64(len(pngBytes)) > maxImageBytes {
					return Item{}, ErrTooLarge
				}
				return Item{Type: TypeImage, Data: pngBytes, SourceApp: srcApp}, nil
			}
		}
	}

	// 3. UTF-8 plain text.
	if typeSet["public.utf8-plain-text"] {
		strObj := objc.Send[objc.ID](pb, selStringForType, nsString("public.utf8-plain-text"))
		if s := goString(strObj); s != "" {
			return Item{Type: TypeText, Data: []byte(s), SourceApp: srcApp}, nil
		}
	}

	return Item{}, ErrEmpty
}

func detectDarwinSourceApp(typeSet map[string]bool) string {
	if typeSet["com.apple.is-remote-clipboard"] {
		return SourceHandoff
	}
	if clsNSWorkspace == 0 {
		return ""
	}
	ws := objc.Send[objc.ID](objc.ID(clsNSWorkspace), selSharedWorkspace)
	if ws == 0 {
		return ""
	}
	app := objc.Send[objc.ID](ws, selFrontmostApplication)
	if app == 0 {
		return ""
	}
	nameObj := objc.Send[objc.ID](app, selLocalizedName)
	return goString(nameObj)
}

func (b *darwinBackend) Write(it Item) error {
	if err := initDarwin(); err != nil {
		return err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	pool := objcAutoreleasePoolPush()
	defer objcAutoreleasePoolPop(pool)

	pb := objc.Send[objc.ID](objc.ID(clsNSPasteboard), selGeneralPasteboard)
	if pb == 0 {
		return ErrBusy
	}
	objc.Send[int64](pb, selClearContents)

	switch it.Type {
	case TypeText:
		ok := objc.Send[bool](pb, selSetStringForType, nsString(string(it.Data)), nsString("public.utf8-plain-text"))
		if !ok {
			return ErrBusy
		}
		return nil
	case TypeImage:
		ok := objc.Send[bool](pb, selSetDataForType, nsData(it.Data), nsString("public.png"))
		if !ok {
			return ErrBusy
		}
		return nil
	default:
		return ErrInvalid
	}
}
