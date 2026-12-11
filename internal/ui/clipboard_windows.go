//go:build windows

package ui

import (
	"errors"
	"fmt"
	"slices"
	"unicode/utf16"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	openClipboard    = user32.NewProc("OpenClipboard")
	closeClipboard   = user32.NewProc("CloseClipboard")
	getClipboardData = user32.NewProc("GetClipboardData")
	setClipboardData = user32.NewProc("SetClipboardData")
	emptyClipboard   = user32.NewProc("EmptyClipboard")
	globalAlloc      = kernel32.NewProc("GlobalAlloc")
	globalFree       = kernel32.NewProc("GlobalFree")
	globalSize       = kernel32.NewProc("GlobalSize")
	globalLock       = kernel32.NewProc("GlobalLock")
	globalUnlock     = kernel32.NewProc("GlobalUnlock")
	registerFormat   = user32.NewProc("RegisterClipboardFormatW")
)

const cfUnicodeText = 13

func ReadClipboardText(hwnd uintptr) (string, error) {
	if ok, _, err := openClipboard.Call(hwnd); ok == 0 {
		return "", fmt.Errorf("OpenClipboard: %w", err)
	}
	defer closeClipboard.Call()
	handle, _, err := getClipboardData.Call(cfUnicodeText)
	if handle == 0 {
		return "", fmt.Errorf("GetClipboardData(CF_UNICODETEXT): %w", err)
	}
	size, _, _ := globalSize.Call(handle)
	if size < 2 || size > 32<<20 {
		return "", errors.New("invalid clipboard text size")
	}
	address, _, err := globalLock.Call(handle)
	if address == 0 {
		return "", fmt.Errorf("GlobalLock: %w", err)
	}
	defer globalUnlock.Call(handle)
	units := unsafe.Slice((*uint16)(nativePointer(address)), int(size/2))
	end := slices.Index(units, 0)
	if end < 0 {
		return "", errors.New("clipboard text is missing its terminator")
	}
	return string(utf16.Decode(units[:end])), nil
}

func WriteClipboardText(hwnd uintptr, text string) error { return writeClipboard(hwnd, text, "") }

// writeClipboard puts text on the clipboard, and with fragment also an HTML
// version of it, so a rich editor keeps the links.
func writeClipboard(hwnd uintptr, text, fragment string) error {
	units, err := windows.UTF16FromString(text)
	if err != nil {
		return err
	}
	textBlock, err := globalCopy(unsafe.Slice((*byte)(unsafe.Pointer(&units[0])), len(units)*2))
	if err != nil {
		return err
	}
	defer func() {
		if textBlock != 0 {
			globalFree.Call(textBlock)
		}
	}()
	var htmlBlock, htmlFormat uintptr
	if fragment != "" {
		if htmlFormat, _, _ = registerFormat.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("HTML Format")))); htmlFormat != 0 {
			if htmlBlock, err = globalCopy(append(clipboardHTML(fragment), 0)); err != nil {
				return err
			}
			defer func() {
				if htmlBlock != 0 {
					globalFree.Call(htmlBlock)
				}
			}()
		}
	}
	if ok, _, err := openClipboard.Call(hwnd); ok == 0 {
		return fmt.Errorf("OpenClipboard: %w", err)
	}
	defer closeClipboard.Call()
	if ok, _, err := emptyClipboard.Call(); ok == 0 {
		return fmt.Errorf("EmptyClipboard: %w", err)
	}
	if result, _, err := setClipboardData.Call(cfUnicodeText, textBlock); result == 0 {
		return fmt.Errorf("SetClipboardData(CF_UNICODETEXT): %w", err)
	}
	textBlock = 0 // The clipboard now owns this block.
	if htmlBlock != 0 {
		if result, _, _ := setClipboardData.Call(htmlFormat, htmlBlock); result != 0 {
			htmlBlock = 0
		}
	}
	return nil
}

// globalCopy copies data into a movable global block for the clipboard.
func globalCopy(data []byte) (uintptr, error) {
	handle, _, err := globalAlloc.Call(2, uintptr(len(data))) // GMEM_MOVEABLE
	if handle == 0 {
		return 0, fmt.Errorf("GlobalAlloc: %w", err)
	}
	address, _, err := globalLock.Call(handle)
	if address == 0 {
		globalFree.Call(handle)
		return 0, fmt.Errorf("GlobalLock: %w", err)
	}
	copy(unsafe.Slice((*byte)(nativePointer(address)), len(data)), data)
	globalUnlock.Call(handle)
	return handle, nil
}
