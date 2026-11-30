package ui

import (
	"fmt"
	"maps"
	"strings"

	"github.com/allisonhere/tidemail/internal/cleanview"
	"github.com/allisonhere/tidemail/internal/db"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

type messageRenderContext struct {
	msg         db.Message
	width       int
	theme       Theme
	plainUI     bool
	filterLinks bool
	bodyStyle   lipgloss.Style
	images      *imageRenderContext
	// clean folds signatures, quoted history and legal footers; nil renders
	// the full body.
	clean *cleanview.Options
}

type messageRenderResult struct {
	body       string
	links      []string
	linkLabels map[string]string
	images     []renderImage
	ok         bool
}

type messageRenderer func(messageRenderContext) messageRenderResult

func (m Model) renderMessageForDisplay(msg db.Message, width int) messageRenderResult {
	msg = m.pgpOverlay(msg)
	key := bodyCacheKey{
		messageID:   msg.ID,
		width:       width,
		theme:       m.styles.Theme.Name,
		plainUI:     m.styles.PlainUI,
		filterLinks: m.cfg.Display.FilterLinks,
		fingerprint: len(msg.BodyHTML) + len(msg.BodyText),
		imageKey:    m.imageRenderKey(msg.ID),
		pgpPlugin:   m.hasPGPPlugin(),
		clean:       m.cleanViewActive(),
	}
	// A message with no ID has no stable identity to cache under — a preview
	// of something not yet stored — so it always renders fresh.
	cacheable := msg.ID != 0
	if cacheable {
		if res, ok := m.bodyCache.get(key); ok {
			// Hand back a copy of the links: callers merge and filter them,
			// and a shared backing array would let one caller's edits reach
			// the cached result.
			res.links = append([]string(nil), res.links...)
			res.linkLabels = maps.Clone(res.linkLabels)
			res.images = append([]renderImage(nil), res.images...)
			return res
		}
	}

	ctx := messageRenderContext{
		msg:         msg,
		width:       width,
		theme:       m.styles.Theme,
		plainUI:     m.styles.PlainUI,
		filterLinks: m.cfg.Display.FilterLinks,
		bodyStyle:   m.styles.ContentBody.Width(width),
		images:      m.imageContext(msg, width),
	}
	if key.clean {
		ctx.clean = &cleanview.Options{Sender: msg.From, Subject: msg.Subject}
	}
	result := renderMessageWithContext(ctx)
	if ctx.clean != nil {
		result.body = styleFoldMarkers(result.body, ctx.theme, ctx.plainUI)
	}
	if m.pgpEncryptedUnread(msg) {
		inner, inset := indentedBody(ctx)
		result.body = indentBlock(inner.bodyStyle.Render(m.pgpCallout()), inset)
	}
	if cacheable {
		stored := result
		stored.links = append([]string(nil), result.links...)
		stored.linkLabels = maps.Clone(result.linkLabels)
		stored.images = append([]renderImage(nil), result.images...)
		m.bodyCache.put(key, stored)
	}
	return result
}

// cleanViewActive reports whether the reading pane folds signatures, quoted
// history and legal footers: the clean_view setting, flipped by w for the
// message on screen.
func (m Model) cleanViewActive() bool {
	return m.cfg.Display.CleanView != m.contentViewToggled
}

// withoutCleanView returns the model rendering full bodies, for text that must
// not be folded: a draft preview, or the whole message copied with V then y.
func (m Model) withoutCleanView() Model {
	m.contentViewToggled = m.cfg.Display.CleanView
	return m
}

// styleFoldMarkers draws each clean-view fold marker as one dim line in place
// of the private-use marker the cleaner wrote.
func styleFoldMarkers(rendered string, th Theme, plainUI bool) string {
	if !strings.ContainsRune(rendered, cleanview.Marker) {
		return rendered
	}
	bg := lipgloss.NewStyle().Background(th.Bg)
	dim := bg.Foreground(messageMutedColor(th)).Italic(true)
	lines := strings.Split(rendered, "\n")
	for i, line := range lines {
		prefix, label, ok := cleanview.FoldLabel(ansi.Strip(line))
		if !ok {
			continue
		}
		if plainUI {
			lines[i] = prefix + label
			continue
		}
		lines[i] = bg.Render(prefix) + dim.Render(label)
	}
	return strings.Join(lines, "\n")
}

// imageRenderKey folds every image-state input that changes a body's bytes
// into the body cache key: whether raster images are enabled, whether remote
// images were allowed for this message, and the store's generation (bumped
// when a remote fetch lands).
func (m Model) imageRenderKey(messageID int64) string {
	if m.images == nil {
		return "off"
	}
	if !m.images.graphics() {
		return "none"
	}
	return fmt.Sprintf("%t:%d", m.images.isAllowed(messageID), m.images.gen())
}

// indentedBody reserves the explicit left inset within the available width.
// At one cell wide omit the inset so the content still has one drawable cell.
func indentedBody(ctx messageRenderContext) (messageRenderContext, int) {
	inset := min(1, max(0, ctx.width-1))
	ctx.width = max(1, ctx.width-inset)
	ctx.bodyStyle = ctx.bodyStyle.Width(ctx.width)
	return ctx, inset
}

func renderMessageWithContext(ctx messageRenderContext) messageRenderResult {
	for _, renderer := range []messageRenderer{
		renderRedditMessage,
		renderHTMLMessage,
		renderPlainTextMessage,
	} {
		if result := renderer(ctx); result.ok {
			return result
		}
	}
	inner, inset := indentedBody(ctx)
	return messageRenderResult{
		body: indentBlock(inner.bodyStyle.Render("No message body."), inset),
		ok:   true,
	}
}

func renderRedditMessage(ctx messageRenderContext) messageRenderResult {
	if ctx.msg.BodyHTML == "" || !isRedditMessage(ctx.msg) {
		return messageRenderResult{}
	}
	ctx, inset := indentedBody(ctx)
	rendered, ok := renderRedditDigestHTML(ctx.msg.BodyHTML, ctx.width, ctx.theme, ctx.plainUI)
	if !ok {
		return messageRenderResult{}
	}
	links := extractRedditPostLinks(ctx.msg.BodyHTML)
	return messageRenderResult{
		body:       indentBlock(ctx.bodyStyle.Render(rendered), inset),
		links:      links,
		linkLabels: extractLinkLabels(ctx.msg.BodyHTML, links),
		ok:         true,
	}
}

func renderHTMLMessage(ctx messageRenderContext) messageRenderResult {
	if ctx.msg.BodyHTML == "" {
		return messageRenderResult{}
	}
	body, images := renderHTMLBodyClean(ctx.msg.BodyHTML, ctx.width, ctx.theme, ctx.plainUI, ctx.filterLinks, ctx.images, ctx.clean)
	if strings.TrimSpace(body) == "" {
		return messageRenderResult{}
	}
	links, labels := extractHTMLLinks(ctx.msg.BodyHTML, "")
	return messageRenderResult{
		body:       body,
		links:      links,
		linkLabels: labels,
		images:     images,
		ok:         true,
	}
}

func renderPlainTextMessage(ctx messageRenderContext) messageRenderResult {
	ctx, inset := indentedBody(ctx)
	content := ctx.msg.BodyText
	if content == "" {
		return messageRenderResult{}
	}
	if ctx.clean != nil {
		content = cleanview.Clean(content, *ctx.clean)
	}
	if ctx.filterLinks {
		content = filterLinksFromContent(content)
	}
	return messageRenderResult{
		body:  indentBlock(ctx.bodyStyle.Render(formatArticleBody(content, ctx.width, ctx.theme, ctx.plainUI)), inset),
		links: extractActionableLinks(ctx.msg.BodyText, ""),
		ok:    true,
	}
}
