//go:build windows

package tunnel

import (
	"bytes"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var tokenPrefix = []byte("carrel-dpapi-v1\n")

func protectToken(data []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append(bytes.Clone(tokenPrefix), unsafe.Slice(out.Data, int(out.Size))...), nil
}

func unprotectToken(data []byte) ([]byte, error) {
	data, ok := bytes.CutPrefix(data, tokenPrefix)
	if !ok || len(data) == 0 {
		return nil, errors.New("invalid saved Cloudflare token")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return bytes.Clone(unsafe.Slice(out.Data, int(out.Size))), nil
}
