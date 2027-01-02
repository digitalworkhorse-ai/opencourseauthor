package app

import (
	"context"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"syscall"
	"testing"

	"github.com/digitalworkhorse-ai/opencourseauthor/material"
)

// cloudFile writes a file and marks it like a file of cloud storage, with a
// reparse point. The test is skipped where that cannot be had.
func cloudFile(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("Close the doors."), 0o644); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	file, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(file)

	// REPARSE_DATA_BUFFER: tag, length of the data, reserved, data.
	data := make([]byte, 8+4)
	binary.LittleEndian.PutUint32(data, 0x9000001A) // IO_REPARSE_TAG_CLOUD
	binary.LittleEndian.PutUint16(data[4:], 4)
	const setReparsePoint = 0x000900A4 // FSCTL_SET_REPARSE_POINT
	var returned uint32
	if err := syscall.DeviceIoControl(file, setReparsePoint, &data[0], uint32(len(data)), nil, 0, &returned, nil); err != nil {
		t.Skip("Windows does not create a reparse point with a cloud tag: ", err)
	}
}

// TestCloudFiles does not open the files: without a cloud provider behind them
// that may fail.
func TestCloudFiles(t *testing.T) {
	folderPath := t.TempDir()
	document, exercise := filepath.Join(folderPath, "a.txt"), filepath.Join(folderPath, "b.h5p")
	for _, path := range []string{document, exercise} {
		cloudFile(t, path)
		info, err := os.Lstat(path)
		if err != nil {
			t.Skip("Windows does not show the file with a cloud tag: ", err)
		}
		if info.Mode().Type() != os.ModeIrregular {
			t.Skip("Windows does not show the reparse point to this program, mode ", info.Mode())
		}
	}

	for _, path := range []string{folderPath, document} {
		files, err := material.Find(path)
		if err != nil || !slices.ContainsFunc(files, func(f material.File) bool { return f.Path == document }) {
			t.Errorf("material.Find(%s) does not find the document: %v %v", path, files, err)
		}
	}
	waiting, _, err := folder{Path: folderPath}.waiting()
	if err != nil || len(waiting) != 1 || waiting[0].Path != document {
		t.Errorf("the folder does not wait with the document: %v %v", waiting, err)
	}
	names, err := (&tools{folder: folderPath}).list(context.Background(), toolArguments{})
	if err != nil || !slices.Equal(names.([]string), []string{"b.h5p"}) {
		t.Errorf("the exercise is not listed: %v %v", names, err)
	}
}

// A folder of cloud storage, such as the OneDrive folder itself, carries such a
// tag too and is read like any other.
func TestCloudFolder(t *testing.T) {
	root := filepath.Join(t.TempDir(), "OneDrive")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	name, err := syscall.UTF16PtrFromString(root)
	if err != nil {
		t.Fatal(err)
	}
	dir, err := syscall.CreateFile(name, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, syscall.FILE_FLAG_OPEN_REPARSE_POINT|syscall.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		t.Fatal(err)
	}
	data := make([]byte, 8+4)
	binary.LittleEndian.PutUint32(data, 0x9000001A)
	binary.LittleEndian.PutUint16(data[4:], 4)
	var returned uint32
	err = syscall.DeviceIoControl(dir, 0x000900A4, &data[0], uint32(len(data)), nil, 0, &returned, nil)
	syscall.CloseHandle(dir)
	if err != nil {
		t.Skip("Windows does not create a reparse point with a cloud tag: ", err)
	}
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("Close the doors."), 0o644); err != nil {
		t.Skip("nothing can be written without a cloud provider: ", err)
	}
	found, err := material.Scan(root)
	if err != nil || len(found.Files) != 1 {
		t.Error("the document is not found: ", found, err)
	}
}
