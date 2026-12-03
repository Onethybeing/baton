//go:build windows

package fsx

import (
	"encoding/binary"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	fileRenameFlagReplaceIfExists = 0x1
	fileRenameFlagPosixSemantics  = 0x2
)

// renameReplace moves tmp over path. It first tries a POSIX-semantics rename (Windows 10 1809+,
// NTFS), which replaces path even while readers have it open with FILE_SHARE_DELETE (as ReadFile
// does): a plain MoveFileEx fails with "Access is denied" until every reader closes the file.
// Falls back to os.Rename where POSIX renames aren't supported.
func renameReplace(tmp, path string) error {
	if err := posixRename(tmp, path); err == nil {
		return nil
	}
	return os.Rename(tmp, path)
}

func posixRename(tmp, path string) error {
	from, err := windows.UTF16PtrFromString(tmp)
	if err != nil {
		return err
	}
	to, err := windows.UTF16FromString(path)
	if err != nil {
		return err
	}
	h, err := windows.CreateFile(from, windows.DELETE|windows.SYNCHRONIZE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	// FILE_RENAME_INFO_EX: ULONG Flags; HANDLE RootDirectory; ULONG FileNameLength; WCHAR FileName[]
	name := to[:len(to)-1] // without the terminating NUL
	off := int(unsafe.Offsetof(renameInfo{}.FileNameLength)) + 4
	buf := make([]byte, off+2*len(name)+2)
	le := binary.LittleEndian
	le.PutUint32(buf[0:], fileRenameFlagReplaceIfExists|fileRenameFlagPosixSemantics)
	le.PutUint32(buf[unsafe.Offsetof(renameInfo{}.FileNameLength):], uint32(2*len(name)))
	for i, c := range name {
		le.PutUint16(buf[off+2*i:], c)
	}
	return windows.SetFileInformationByHandle(h, windows.FileRenameInfoEx, &buf[0], uint32(len(buf)))
}

// renameInfo mirrors FILE_RENAME_INFO_EX's header to get the platform's field offsets.
type renameInfo struct {
	Flags          uint32
	RootDirectory  windows.Handle
	FileNameLength uint32
}
