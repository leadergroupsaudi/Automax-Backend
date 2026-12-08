package services

import (
	"mime"
	"path/filepath"
	"strings"

	"github.com/automax/backend/internal/models"
)

// EOFileRef is one Documenta file id a record holds, with the field it is in.
type EOFileRef struct {
	FieldKey string
	FileID   string
}

// EORecordFileRefs lists the Documenta file ids the record's `file` and
// `multi_file` fields hold NOW, in field order (fields as ResolveEffectiveFields
// orders them) and then in the order of ids within a field.
//
// fields are the record type's EFFECTIVE fields, inherited ones included. The
// values are read across both storage places (columns and the values jsonb),
// exactly as the save pipeline sees them. Either value shape is read in either
// kind (a bare id or a list), because a field re-kinded since the value was
// saved still holds a real file. Strings that are not Documenta file ids are
// skipped, and an id held by two fields is listed once, under the first.
func EORecordFileRefs(fields []models.EOFieldDef, rec *models.EORecord) []EOFileRef {
	if rec == nil {
		return nil
	}
	stored := eoFlattenStored(rec)
	seen := map[string]bool{}
	var out []EOFileRef
	add := func(key string, v any) {
		s, ok := v.(string)
		if !ok {
			return
		}
		s = strings.TrimSpace(s)
		if !eoIsDocumentaFileID(s) || seen[strings.ToLower(s)] {
			return
		}
		seen[strings.ToLower(s)] = true
		out = append(out, EOFileRef{FieldKey: key, FileID: s})
	}
	for _, f := range fields {
		if f.Kind != models.EOKindFile && f.Kind != models.EOKindMultiFile {
			continue
		}
		v, ok := stored[f.Key]
		if !ok || v == nil {
			continue
		}
		if _, isString := v.(string); isString {
			add(f.Key, v)
			continue
		}
		if list, ok := eoValueList(v); ok {
			for _, item := range list {
				add(f.Key, item)
			}
		}
	}
	return out
}

// eoMimeByExtension is consulted before the system's mime table, which
// differs between hosts (and is nearly empty in a scratch container).
var eoMimeByExtension = map[string]string{
	".pdf":  "application/pdf",
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".gif":  "image/gif",
	".webp": "image/webp",
	".bmp":  "image/bmp",
	".tif":  "image/tiff",
	".tiff": "image/tiff",
	".svg":  "image/svg+xml",
	".heic": "image/heic",
	".txt":  "text/plain",
	".csv":  "text/csv",
	".htm":  "text/html",
	".html": "text/html",
	".xml":  "application/xml",
	".json": "application/json",
	".doc":  "application/msword",
	".docx": "application/vnd.openxmlformats-officedocument.wordprocessingml.document",
	".xls":  "application/vnd.ms-excel",
	".xlsx": "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet",
	".ppt":  "application/vnd.ms-powerpoint",
	".pptx": "application/vnd.openxmlformats-officedocument.presentationml.presentation",
	".zip":  "application/zip",
	".rar":  "application/vnd.rar",
	".7z":   "application/x-7z-compressed",
	".mp3":  "audio/mpeg",
	".wav":  "audio/wav",
	".mp4":  "video/mp4",
	".mov":  "video/quicktime",
	".msg":  "application/vnd.ms-outlook",
	".eml":  "message/rfc822",
}

// EOIsGenericMime reports whether a declared type says nothing about the
// file: empty or application/octet-stream.
func EOIsGenericMime(m string) bool {
	m = EONormaliseMime(m)
	return m == "" || m == "application/octet-stream"
}

// EONormaliseMime lowercases a type and drops its parameters.
func EONormaliseMime(m string) string {
	if i := strings.IndexByte(m, ';'); i >= 0 {
		m = m[:i]
	}
	return strings.ToLower(strings.TrimSpace(m))
}

// EOMimeFromName derives a type from the file name's extension, or answers
// application/octet-stream when the extension is unknown.
func EOMimeFromName(name string) string {
	ext := strings.ToLower(filepath.Ext(strings.TrimSpace(name)))
	if ext == "" {
		return "application/octet-stream"
	}
	if m, ok := eoMimeByExtension[ext]; ok {
		return m
	}
	if m := EONormaliseMime(mime.TypeByExtension(ext)); m != "" {
		return m
	}
	return "application/octet-stream"
}

// EOResolveMime picks the first informative type among the candidates and
// falls back to the name's extension.
func EOResolveMime(name string, candidates ...string) string {
	for _, c := range candidates {
		if !EOIsGenericMime(c) {
			return EONormaliseMime(c)
		}
	}
	return EOMimeFromName(name)
}

// EOIsActiveContent reports whether a file of this type or name could run
// script when rendered by a browser: HTML, SVG and XML. Such files are never
// served inline.
func EOIsActiveContent(mimeType, name string) bool {
	switch EONormaliseMime(mimeType) {
	case "text/html", "application/xhtml+xml", "image/svg+xml", "text/xml", "application/xml":
		return true
	}
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(name))) {
	case ".html", ".htm", ".xhtml", ".svg", ".svgz", ".xml", ".xht", ".shtml":
		return true
	}
	return false
}
