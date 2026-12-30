package main

import (
	"encoding/json"
	"errors"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// DPAPI binds notification text and report URLs to this Windows user.
func protectHistory(data []byte, decrypt bool) ([]byte, error) {
	if len(data) == 0 || len(data) > 16<<20 {
		return nil, errors.New("通知记录大小异常")
	}
	src := windows.DataBlob{Size: uint32(len(data)), Data: &data[0]}
	var dst windows.DataBlob
	var err error
	if decrypt {
		err = windows.CryptUnprotectData(&src, nil, nil, 0, nil, 1, &dst)
	} else {
		err = windows.CryptProtectData(&src, nil, nil, 0, nil, 1, &dst)
	}
	if err != nil {
		return nil, err
	}
	if dst.Data == nil {
		return nil, nil
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(dst.Data))))
	return append([]byte(nil), unsafe.Slice(dst.Data, dst.Size)...), nil
}

func loadHistory(path string) (inbox, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	data, err := protectHistory(raw, true)
	if err != nil {
		return nil, err
	}
	var h inbox
	if err := json.Unmarshal(data, &h); err != nil {
		return nil, err
	}
	return h[:min(maxInboxEntries, len(h))], nil
}

const maxHistoryRawBytes = 12 << 20 // Keep headroom under the 16 MiB DPAPI blob limit.

func (h inbox) save(path string) error { _, err := h.saveRetained(path); return err }

func (h inbox) saveRetained(path string) (inbox, error) {
	trimmed := h
	raw, err := json.Marshal(trimmed)
	if err != nil {
		return nil, err
	}
	for len(raw) > maxHistoryRawBytes && len(trimmed) > 1 {
		nextLen := len(trimmed) * 3 / 4
		if nextLen == len(trimmed) {
			nextLen = len(trimmed) - 1
		}
		trimmed = trimmed[:nextLen]
		raw, err = json.Marshal(trimmed)
		if err != nil {
			return nil, err
		}
	}
	data, err := protectHistory(raw, false)
	if err != nil {
		return nil, err
	}
	if err = atomicWrite(path, data); err != nil {
		return nil, err
	}
	return trimmed, nil
}
