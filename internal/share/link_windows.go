//go:build windows

package share

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf16"
)

const (
	fsctlSetReparsePoint   = 0x000900A4
	ioReparseTagMountPoint = 0xA0000003
	fileFlagOpenReparse    = 0x00200000
)

// link creates a directory junction at `at` pointing to `target` through the Windows API
// (no admin rights needed, no cmd.exe, so no quoting problems with &, % or quotes in paths).
func link(target, at string) error {
	abs, err := filepath.Abs(target)
	if err != nil {
		return err
	}
	if err := os.Mkdir(at, 0o755); err != nil {
		return err
	}
	ok := false
	defer func() {
		if !ok {
			os.Remove(at)
		}
	}()
	p, err := syscall.UTF16PtrFromString(at)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(p, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING,
		syscall.FILE_FLAG_BACKUP_SEMANTICS|fileFlagOpenReparse, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)

	subst := utf16.Encode([]rune(`\??\` + abs))
	print := utf16.Encode([]rune(abs))
	// REPARSE_DATA_BUFFER (mount point): tag, data length, reserved, then 4 offsets/lengths, then names.
	pathBuf := make([]uint16, 0, len(subst)+len(print)+2)
	pathBuf = append(append(append(append(pathBuf, subst...), 0), print...), 0)
	dataLen := 8 + 2*len(pathBuf)
	buf := make([]byte, 8+dataLen)
	le := binary.LittleEndian
	le.PutUint32(buf[0:], ioReparseTagMountPoint)
	le.PutUint16(buf[4:], uint16(dataLen))
	le.PutUint16(buf[8:], 0)                         // substitute name offset
	le.PutUint16(buf[10:], uint16(2*len(subst)))     // substitute name length (bytes, no NUL)
	le.PutUint16(buf[12:], uint16(2*(len(subst)+1))) // print name offset
	le.PutUint16(buf[14:], uint16(2*len(print)))     // print name length
	for i, c := range pathBuf {
		le.PutUint16(buf[16+2*i:], c)
	}
	var ret uint32
	if err := syscall.DeviceIoControl(h, fsctlSetReparsePoint, &buf[0], uint32(len(buf)), nil, 0, &ret, nil); err != nil {
		return err
	}
	ok = true
	return nil
}

// IsLink reports whether path is a junction or symlink (any reparse point), never following it.
func IsLink(path string) bool {
	p, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return false
	}
	a, err := syscall.GetFileAttributes(p)
	return err == nil && a&syscall.FILE_ATTRIBUTE_REPARSE_POINT != 0
}
