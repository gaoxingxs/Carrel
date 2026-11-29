//go:build windows

package remote

import (
	"bytes"
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

var clientKeyPrefix = []byte("carrel-client-key-dpapi-v1\n")

func protectClientKey(data []byte) ([]byte, error) {
	if len(data) != 32 {
		return nil, errors.New("invalid client key")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append(bytes.Clone(clientKeyPrefix), unsafe.Slice(out.Data, int(out.Size))...), nil
}

func unprotectClientKey(data []byte) ([]byte, error) {
	data, ok := bytes.CutPrefix(data, clientKeyPrefix)
	if !ok || len(data) == 0 {
		return nil, errors.New("invalid saved client key")
	}
	in := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return bytes.Clone(unsafe.Slice(out.Data, int(out.Size))), nil
}
