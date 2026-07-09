package app

import (
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/jaylen/karsa/internal/channels"
)

const (
	maxOutboundFileSize = 10 << 20 // 10 MiB per file
	maxOutboundFiles    = 5        // cap files per reply
)

// markdownRefRe matches a markdown image (`![alt](target)`) or link
// (`[label](target)`). Group 1 is "!" for images, group 2 the label/alt, group
// 3 the target.
var markdownRefRe = regexp.MustCompile(`(!?)\[([^\]]*)\]\(([^)\s]+)\)`)

// ResolveOutbound implements channels.OutboundResolver: it turns local files the
// agent referenced via markdown into outbound media and removes those
// references from the text. Paths are scoped to the session's working directory.
func (a *App) ResolveOutbound(chatID, finalText string) (string, []channels.OutboundMedia) {
	workingDir := a.resolveSessionWorkingDir(chatID)
	if workingDir == "" {
		return finalText, nil
	}
	return parseOutboundRefs(workingDir, finalText)
}

// parseOutboundRefs is the pure core of ResolveOutbound: it scans text for
// markdown references to local files within workingDir, reads them as media, and
// returns the text with those references removed (images dropped, links replaced
// by their label). External URLs, out-of-dir paths, missing files, and oversize
// files are left untouched.
func parseOutboundRefs(workingDir, text string) (string, []channels.OutboundMedia) {
	matches := markdownRefRe.FindAllStringSubmatchIndex(text, -1)
	if len(matches) == 0 {
		return text, nil
	}

	var (
		media   []channels.OutboundMedia
		out     strings.Builder
		lastEnd int
	)
	for _, mIdx := range matches {
		isImageSyntax := text[mIdx[2]:mIdx[3]] == "!"
		label := text[mIdx[4]:mIdx[5]]
		target := text[mIdx[6]:mIdx[7]]

		att, ok := readLocalMedia(workingDir, target)
		if !ok || len(media) >= maxOutboundFiles {
			continue // leave this reference in the text as-is
		}
		// Use the markdown's image syntax OR a detected image mime.
		att.IsImage = att.IsImage || isImageSyntax
		media = append(media, att)

		// Replace the matched token: drop images entirely, keep a link's label.
		out.WriteString(text[lastEnd:mIdx[0]])
		if !isImageSyntax && label != "" {
			out.WriteString(label)
		}
		lastEnd = mIdx[1]
	}
	out.WriteString(text[lastEnd:])

	if len(media) == 0 {
		return text, nil
	}
	cleaned := collapseSpaces(out.String())
	return cleaned, media
}

// readLocalMedia resolves target (relative to workingDir, or absolute but inside
// it) to a readable regular file under the size limit and returns it as media.
func readLocalMedia(workingDir, target string) (channels.OutboundMedia, bool) {
	target = strings.TrimSpace(target)
	if target == "" || strings.Contains(target, "://") || strings.HasPrefix(target, "#") || strings.HasPrefix(target, "mailto:") {
		return channels.OutboundMedia{}, false
	}

	path := target
	if !filepath.IsAbs(path) {
		path = filepath.Join(workingDir, path)
	}
	path = filepath.Clean(path)

	// Confine to the working directory (no `..` escape).
	rel, err := filepath.Rel(workingDir, path)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return channels.OutboundMedia{}, false
	}

	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxOutboundFileSize {
		return channels.OutboundMedia{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return channels.OutboundMedia{}, false
	}

	mime := http.DetectContentType(data)
	return channels.OutboundMedia{
		Name:     filepath.Base(path),
		MimeType: mime,
		Data:     data,
		IsImage:  strings.HasPrefix(mime, "image/"),
	}, true
}

// collapseSpaces tidies up text left behind after removing references.
func collapseSpaces(s string) string {
	s = regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(s, " ")
	s = regexp.MustCompile(`\n{3,}`).ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

var _ channels.OutboundResolver = (*App)(nil)

// imGuidance is appended to the session prompt of IM-driven runs so the agent
// knows its replies reach a phone and how to send back files it produces. This
// is what turns the outbound-media plumbing into proactive behavior.
const imGuidance = "\n\n## Remote session (instant messaging)\n" +
	"You are being driven from the user's phone over a chat app; your reply is delivered as a chat message. " +
	"Keep replies concise and mobile-friendly.\n" +
	"To send the user a file you produced (an image, chart, document, …), reference it with markdown using a path " +
	"inside the working directory: `![description](relative/path.png)` for an image, `[label](relative/path.ext)` for any " +
	"other file. The referenced file is uploaded and delivered to their phone, and the markdown is removed from the text. " +
	"Only local files inside the working directory are sent; external URLs are left as-is.\n"

// appendIMGuidance adds the IM reply guidance to a session prompt.
func appendIMGuidance(sessionPrompt string) string {
	return sessionPrompt + imGuidance
}
