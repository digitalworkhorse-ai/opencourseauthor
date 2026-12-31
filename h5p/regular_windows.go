package h5p

import "syscall"

// reparseTag returns the reparse tag of the file at path, 0 if it has none or
// cannot be looked at. The file is not opened.
func reparseTag(path string) uint32 {
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		return 0
	}
	var found syscall.Win32finddata
	search, err := syscall.FindFirstFile(name, &found)
	if err != nil {
		return 0
	}
	syscall.FindClose(search)
	if found.FileAttributes&syscall.FILE_ATTRIBUTE_REPARSE_POINT == 0 {
		return 0 // Reserved0 means nothing then
	}
	return found.Reserved0
}
