package h5p

import "io/fs"

// tagOf is replaced by tests.
var tagOf = reparseTag

// IsRegular reports whether the file at path, which has this mode, can be used
// like a regular file. Besides regular files these are the files of OneDrive and
// other cloud storage on Windows ("Files On-Demand"): Go calls them irregular,
// but opening them reads them like any other file.
func IsRegular(path string, mode fs.FileMode) bool {
	return mode.IsRegular() || mode.Type() == fs.ModeIrregular && isCloudTag(tagOf(path))
}

// isCloudTag reports whether a reparse tag is IO_REPARSE_TAG_CLOUD or one of
// IO_REPARSE_TAG_CLOUD_1 to _F, which differ in the four bits that are masked.
func isCloudTag(tag uint32) bool { return tag&0xFFFF0FFF == 0x9000001A }
