package h5p

import (
	"io/fs"
	"testing"
)

func TestIsRegular(t *testing.T) {
	const cloud, appExecLink = 0x9000601A, 0x8000001B
	old := tagOf
	t.Cleanup(func() { tagOf = old })
	for _, c := range []struct {
		name string
		mode fs.FileMode
		tag  uint32
		want bool
	}{
		{"file", 0o644, 0, true},
		{"cloud file", fs.ModeIrregular | 0o666, cloud, true},
		{"read only cloud file", fs.ModeIrregular | 0o444, cloud, true},
		{"other irregular file", fs.ModeIrregular | 0o666, appExecLink, false},
		{"irregular file without a tag", fs.ModeIrregular | 0o666, 0, false},
		{"cloud folder", fs.ModeDir | fs.ModeIrregular | 0o777, cloud, false},
		{"folder", fs.ModeDir | 0o777, 0, false},
		{"link", fs.ModeSymlink | 0o666, cloud, false},
		{"pipe", fs.ModeNamedPipe | 0o666, cloud, false},
	} {
		tagOf = func(string) uint32 { return c.tag }
		if got := IsRegular("file", c.mode); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCloudTag(t *testing.T) {
	for variant := range uint32(16) {
		if tag := 0x9000001A | variant<<12; !isCloudTag(tag) {
			t.Errorf("%#x is a cloud tag", tag)
		}
	}
	for _, tag := range []uint32{
		0,
		0xA000000C, // symlink
		0xA0000003, // mount point
		0x80000013, // deduplication
		0x8000001B, // app exec link
		0x80000023, // AF_UNIX
		0x9000001C, // projected file system
		0x9001001A,
		0x8000001A,
	} {
		if isCloudTag(tag) {
			t.Errorf("%#x is not a cloud tag", tag)
		}
	}
}
