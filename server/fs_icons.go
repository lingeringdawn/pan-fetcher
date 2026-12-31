package server

import (
	"path/filepath"
	"strings"
)

// fsIconKey picks the icon name (from the navIconSVG table) for one filesystem
// entry.
//
// The file manager used to show the same 📄 for every non-folder entry, which
// made a folder of videos, subtitles and archives impossible to scan. The key
// is resolved on the server so the template stays a plain lookup and the mapping
// can be unit-tested without a browser.
func fsIconKey(name string, isDir bool) string {
	if isDir {
		return "folder"
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "mkv", "mp4", "avi", "mov", "wmv", "flv", "ts", "m2ts", "m4v", "webm", "mpg", "mpeg", "rmvb", "3gp":
		return "video"
	case "mp3", "flac", "wav", "aac", "m4a", "ogg", "opus", "wma", "ape", "dts":
		return "audio"
	case "jpg", "jpeg", "png", "gif", "bmp", "webp", "svg", "heic", "tif", "tiff":
		return "image"
	case "zip", "rar", "7z", "tar", "gz", "bz2", "xz", "iso":
		return "archive"
	case "ass", "ssa", "srt", "sup", "sub", "vtt", "idx":
		return "subtitle"
	case "pdf", "epub", "txt", "md", "nfo", "azw3", "mobi", "doc", "docx":
		return "file"
	}
	return "file"
}
