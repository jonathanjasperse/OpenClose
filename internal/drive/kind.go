package drive

import (
	"path"
	"strings"
)

// kinds says how the phone shows a file, by its ending.
var kinds = map[string]string{}

// types are given by us: Windows keeps its own list, which programs change.
var types = map[string]string{
	".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".jfif": "image/jpeg", ".png": "image/png", ".gif": "image/gif",
	".webp": "image/webp", ".bmp": "image/bmp", ".avif": "image/avif", ".svg": "image/svg+xml", ".ico": "image/x-icon",
	".heic": "image/heic", ".heif": "image/heif", ".tif": "image/tiff", ".tiff": "image/tiff",
	".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".webm": "video/webm", ".mkv": "video/x-matroska",
	".avi": "video/x-msvideo", ".3gp": "video/3gpp", ".mpg": "video/mpeg", ".mpeg": "video/mpeg", ".wmv": "video/x-ms-wmv",
	".mp3": "audio/mpeg", ".m4a": "audio/mp4", ".aac": "audio/aac", ".wav": "audio/wav", ".flac": "audio/flac",
	".ogg": "audio/ogg", ".oga": "audio/ogg", ".opus": "audio/ogg", ".wma": "audio/x-ms-wma", ".aif": "audio/aiff", ".aiff": "audio/aiff",
	".mid": "audio/midi", ".midi": "audio/midi",
	".pdf": "application/pdf",
}

func init() {
	for ext, t := range types {
		kinds[ext], _, _ = strings.Cut(t, "/")
	}
	kinds[".pdf"] = "pdf"
	for kind, list := range map[string]string{
		"document": "docx docm dotx doc odt rtf pages epub",
		"sheet":    "xlsx xlsm xltx xls csv tsv ods numbers",
		"slides":   "pptx pptm ppt odp key",
		"text":     "txt md markdown log srt vtt eml tex nfo",
		"code": "html htm json jsonl xml yaml yml ini cfg conf toml env go py js mjs cjs ts tsx jsx java c h cc cpp hpp cs rb php swift kt " +
			"rs sql sh ps1 psm1 bat cmd css scss less r m lua vue gradle properties cmake mk diff patch reg plist lock",
		"archive": "zip rar 7z tar gz tgz bz2 xz iso cab",
		"app":     "exe msi apk dmg pkg deb rpm appimage",
	} {
		for _, ext := range strings.Fields(list) {
			kinds["."+ext] = kind
		}
	}
}

// Kind is folder, image, video, audio, pdf, document, sheet, slides, text,
// code, archive, app or other.
func Kind(name string) string {
	if k := kinds[strings.ToLower(path.Ext(name))]; k != "" {
		return k
	}
	switch strings.ToLower(name) {
	case "readme", "license", "makefile", "dockerfile", ".gitignore", ".gitattributes", ".editorconfig":
		return "text"
	}
	return "other"
}

// Type is the kind of data in a file, for what the phone can play or show.
func Type(name string) string {
	if t := types[strings.ToLower(path.Ext(name))]; t != "" {
		return t
	}
	return "application/octet-stream"
}
