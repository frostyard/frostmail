// Package mail handles attachment opening and thumbnails for the desktop app.
package mail

import "github.com/frostyard/frostmail/internal/desktop/opener"

// attachmentExtensions are the kinds of attachment the app opens with the
// system's handler: documents, pictures, sound, video, archives and the
// like. Anything else, which includes every type that runs or redirects
// and types a browser would run (HTML, SVG), is refused: "Save As…" keeps
// it instead.
var attachmentExtensions = []string{
	".pdf", ".txt", ".log", ".csv", ".tsv", ".md", ".rtf",
	".doc", ".docx", ".odt", ".xls", ".xlsx", ".ods", ".ppt", ".pptx", ".odp", ".pages", ".numbers", ".key", ".epub",
	".png", ".jpg", ".jpeg", ".gif", ".webp", ".bmp", ".tif", ".tiff", ".heic", ".heif", ".avif",
	".mp3", ".m4a", ".aac", ".wav", ".ogg", ".oga", ".opus", ".flac",
	".mp4", ".m4v", ".mov", ".mkv", ".webm", ".avi", ".ogv",
	".zip", ".tar", ".gz", ".tgz", ".bz2", ".xz", ".7z", ".rar",
	".ics", ".vcf", ".eml",
}

// AttachmentOpener checks attachments under root before the system's
// handler opens them.
func AttachmentOpener(root string) opener.Opener {
	return opener.Opener{Roots: []string{root}, Extensions: attachmentExtensions}
}
