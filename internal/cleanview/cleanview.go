// Package cleanview folds the parts of an email that rarely matter on a first
// read (signatures, quoted history, legal footers) into one-line markers, and
// strips link and preheader noise. It works on plain-text bodies and on the
// Markdown the HTML reader produces.
//
// It never removes the message's own new text. Every rule is conservative: a
// block is folded only when its shape is unambiguous, and when folding would
// leave nothing of the sender's own words the text is shown as it is.
package cleanview

import (
	"net/mail"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Marker starts every fold line in Clean's output. It is a private-use rune,
// so the reader can find fold lines after rendering and style them; Clean
// strips it from its input so message text can never forge one. (U+E000 and
// U+E001 already mark image positions in the HTML reader.)
const Marker rune = 0xE0F0

// Reserved is a second private-use rune the reader uses to hide '@' from the
// Markdown renderer. Clean strips it from its input for the same reason.
const Reserved rune = 0xE0F1

// Options describes the message being cleaned.
type Options struct {
	// Sender is the From header. Its display name anchors signatures that
	// have no delimiter ("Dana Reyes" followed by a contact block).
	Sender string
	// Subject marks forwards (Fw:, Fwd:), whose first quoted message is the
	// content and stays visible.
	Subject string
	// Markdown is set for the HTML reader's Markdown intermediate, where
	// emphasis and escapes wrap header labels and delimiters.
	Markdown bool
}

// FoldLabel reports whether a rendered line is a fold marker, returning the
// text before the marker (indent or quote bars) and the label after it.
func FoldLabel(line string) (prefix, label string, ok bool) {
	i := strings.IndexRune(line, Marker)
	if i < 0 {
		return "", "", false
	}
	return line[:i], strings.TrimRight(line[i+utf8.RuneLen(Marker):], " \t"), true
}

// Clean returns text with noise removed and foldable blocks replaced by one
// marker line each.
func Clean(text string, opts Options) string {
	text = normalize(text)
	text = stripLinkNoise(text, opts.Markdown)
	c := cleaner{opts: opts, sender: senderName(opts.Sender)}
	lines := strings.Split(text, "\n")
	c.norm = make([]string, len(lines))
	for i, l := range lines {
		c.norm[i] = normLine(l, opts.Markdown)
	}
	c.lines = lines
	items := c.clean(0, len(lines), isForwardSubject(opts.Subject))
	if !hasVisible(items) {
		items = textItems(lines, 0, len(lines))
	}
	return assemble(items)
}

type fold struct {
	signature bool
	legal     bool
	quoted    int
}

// item is one output line: message text, or a fold standing for many lines.
type item struct {
	line string
	fold *fold
}

type cleaner struct {
	opts   Options
	sender string
	lines  []string
	norm   []string // lines with quote markers, emphasis and escapes removed
}

// clean handles lines[from:to]. forward keeps the first quoted message
// visible, because in a forward that message is the content.
func (c *cleaner) clean(from, to int, forward bool) []item {
	q, span, kind := c.findHistory(from, to)
	end := to
	if q >= 0 {
		end = q
	}
	items := c.cleanNew(from, end)
	if q < 0 {
		return items
	}
	if kind == kindQuoteRun && !hasVisible(items) {
		// Nothing but quoted text: it is all there is to read.
		return textItems(c.lines, from, to)
	}
	if forward || kind == kindForward || !hasVisible(items) || c.pointsBelow(from, end) {
		items = append(items, textItems(c.lines, q, q+span)...)
		return append(items, c.clean(q+span, to, false)...)
	}
	n := c.countHeaders(q, to)
	if n == 0 {
		n = 1
	}
	return append(items, item{fold: &fold{quoted: n}})
}

// pointsBelow reports whether the new text sends the reader to the quoted
// message ("See below"), which then is the content and stays visible.
func (c *cleaner) pointsBelow(from, to int) bool {
	for i := from; i < to; i++ {
		if seeBelowRe.MatchString(c.norm[i]) {
			return true
		}
	}
	return false
}

// cleanNew handles the sender's own text: it folds the signature and any
// legal paragraphs, and keeps everything else.
func (c *cleaner) cleanNew(from, to int) []item {
	sig := c.signatureStart(from, to)
	var items []item
	for i := from; i < sig; {
		if end, ok := c.legalParagraph(i, sig); ok {
			items = append(items, item{fold: &fold{legal: true}})
			i = end
			continue
		}
		items = append(items, item{line: c.lines[i]})
		i++
	}
	if sig < to {
		items = append(items, item{fold: &fold{signature: true}})
	}
	return items
}

// signatureStart returns where the signature in lines[from:to] begins, or to
// when there is none.
func (c *cleaner) signatureStart(from, to int) int {
	start := to
	for i := from; i < to; i++ {
		if c.norm[i] == "--" && !isQuoted(c.lines[i]) {
			if n := c.nonBlank(i+1, to); n >= 1 && n <= 25 {
				start = i
				break
			}
		}
	}
	if last := c.lastNonBlank(from, start); last >= 0 && mobileRe.MatchString(c.norm[last]) && !isQuoted(c.lines[last]) {
		start = last
	}
	for i := from; i < start; i++ {
		t := c.norm[i]
		if t == "" || isQuoted(c.lines[i]) {
			continue
		}
		anchor := -1
		switch {
		case valedictionRe.MatchString(t) && c.lastNonBlank(from, i) >= 0:
			// A sign-off closes text; "Thanks Jordan" on top opens it. The
			// name under it stays, even past a blank line.
			anchor = i + 1
			if n := c.nextNonBlank(i+1, start); n >= 0 && isNameLine(c.norm[n]) {
				anchor = n + 1
			}
		case c.isSenderLine(t):
			anchor = i
		}
		if anchor < 0 || anchor >= start {
			continue
		}
		if c.sigTail(anchor, start) {
			start = anchor
			break
		}
	}
	// HTML layout tables arrive as code fences. A signature that starts
	// inside one takes its opening fence too, or the kept text ends in an
	// unclosed fence.
	if p := c.lastNonBlank(from, start); c.opts.Markdown && start < to && p >= 0 && isFence(c.norm[p]) && c.fencesBefore(p)%2 == 0 {
		start = p
	}
	return start
}

func isFence(t string) bool { return strings.HasPrefix(t, "```") }

// fencesBefore counts code-fence lines above lines[i].
func (c *cleaner) fencesBefore(i int) int {
	n := 0
	for _, t := range c.norm[:i] {
		if isFence(t) {
			n++
		}
	}
	return n
}

// sigTail reports whether lines[from:to] read as a contact block: short
// lines, at least one phone, address, link or embedded image, and no prose.
func (c *cleaner) sigTail(from, to int) bool {
	lines, contact := 0, false
	for i := from; i < to; i++ {
		t := c.norm[i]
		if t == "" {
			continue
		}
		if isQuoted(c.lines[i]) || !sigLike(t) {
			return false
		}
		lines++
		if contactRe.MatchString(t) {
			contact = true
		}
	}
	return contact && lines >= 2 && lines <= 15
}

func sigLike(t string) bool {
	words := strings.Fields(t)
	if len(words) > 12 {
		return false
	}
	if utf8.RuneCountInString(t) > 120 && (len(words) > 3 || !urlRe.MatchString(t)) {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(t)
	if last == '?' {
		return false
	}
	return last != '.' && last != '!' || len(words) < 8
}

func isNameLine(t string) bool {
	words := strings.Fields(t)
	if len(words) == 0 || len(words) > 3 || utf8.RuneCountInString(t) > 30 {
		return false
	}
	return !strings.ContainsAny(t, "0123456789@:/")
}

func (c *cleaner) isSenderLine(t string) bool {
	if c.sender == "" || len(t) > 80 || len(t) < len(c.sender) {
		return false
	}
	if !strings.EqualFold(t[:len(c.sender)], c.sender) {
		return false
	}
	rest := t[len(c.sender):]
	return rest == "" || strings.ContainsAny(rest[:1], " |,-–—·")
}

// legalParagraph reports whether the paragraph starting at lines[i] is legal
// boilerplate, returning the index just past it.
func (c *cleaner) legalParagraph(i, to int) (int, bool) {
	if c.norm[i] == "" || isQuoted(c.lines[i]) || (i > 0 && c.norm[i-1] != "" && !isQuoted(c.lines[i-1])) {
		return 0, false
	}
	end := i
	for end < to && c.norm[end] != "" && !isQuoted(c.lines[end]) {
		end++
	}
	text := strings.Join(c.norm[i:end], " ")
	if len(strings.Fields(text)) < 15 {
		return 0, false
	}
	hits := 0
	for _, re := range legalRes {
		if re.MatchString(text) {
			hits++
		}
	}
	return end, hits >= 3
}

// Kinds of quoted-history start.
const (
	kindNone = iota
	kindReply
	kindForward
	kindQuoteRun
)

// findHistory finds where quoted history starts in lines[from:to]: the first
// reply or forward header, or a run of quoted lines that runs to the end. It
// returns the header's length in lines (0 for a bare quote run).
func (c *cleaner) findHistory(from, to int) (int, int, int) {
	for i := from; i < to; i++ {
		if span, kind, attribution := c.headerAt(i, to); span > 0 {
			if !attribution || c.quotedToEnd(i+span, to) {
				return i, span, kind
			}
			i += span - 1
			continue
		}
		if isQuoted(c.lines[i]) && c.norm[i] != "" && c.quotedToEnd(i, to) {
			return i, 0, kindQuoteRun
		}
	}
	return -1, 0, kindNone
}

// quotedToEnd reports whether lines[from:to] hold only quoted or blank lines,
// i.e. no reply text follows. Interleaved replies are never folded.
func (c *cleaner) quotedToEnd(from, to int) bool {
	for i := from; i < to; i++ {
		if c.norm[i] != "" && !isQuoted(c.lines[i]) {
			return false
		}
	}
	return true
}

func (c *cleaner) countHeaders(from, to int) int {
	n := 0
	for i := from; i < to; i++ {
		if span, _, _ := c.headerAt(i, to); span > 0 {
			n++
			i += span - 1
		}
	}
	return n
}

// headerAt reports a reply or forward header starting at lines[i]: its length
// in lines, its kind, and whether it is an "On … wrote:" attribution (whose
// quoted text is marked with >, so it can be told apart from inline replies).
func (c *cleaner) headerAt(i, to int) (int, int, bool) {
	t := c.norm[i]
	if t == "" {
		return 0, kindNone, false
	}
	if separatorRe.MatchString(t) {
		if j := c.nextNonBlank(i+1, min(to, i+3)); j >= 0 {
			if end, ok := c.fromBlock(j, to); ok {
				return end - i, kindReply, false
			}
		}
		return 0, kindNone, false
	}
	if m := markerRe.FindStringSubmatch(t); m != nil {
		kind := kindReply
		if forwardMarkerRe.MatchString(m[0]) {
			kind = kindForward
		}
		end := i + 1
		if j := c.nextNonBlank(i+1, min(to, i+3)); j >= 0 {
			if e, ok := c.fromBlock(j, to); ok {
				end = e
			}
		}
		return end - i, kind, false
	}
	if end, ok := c.fromBlock(i, to); ok {
		return end - i, kindReply, false
	}
	joined := t
	for k := 0; k < 3 && i+k < to; k++ {
		if k > 0 {
			if c.norm[i+k] == "" {
				break
			}
			joined += " " + c.norm[i+k]
		}
		if len(joined) > 400 || !wroteRe.MatchString(joined) {
			continue
		}
		if onRe.MatchString(t) {
			return k + 1, kindReply, true
		}
		if k == 0 {
			if j := c.nextNonBlank(i+1, min(to, i+3)); j >= 0 && isQuoted(c.lines[j]) {
				return 1, kindReply, true
			}
		}
		break
	}
	return 0, kindNone, false
}

// fromBlock reports an Outlook-style header block (From:, Sent:, To:,
// Subject:) starting at lines[i], returning the index just past it.
func (c *cleaner) fromBlock(i, to int) (int, bool) {
	if !fromRe.MatchString(c.norm[i]) {
		return 0, false
	}
	end, dated, fields := i+1, false, 0
	for j := i + 1; j < to && j < i+16; j++ {
		t := c.norm[j]
		if t == "" {
			continue
		}
		if !fieldRe.MatchString(t) {
			break
		}
		fields++
		if dateFieldRe.MatchString(t) {
			dated = true
		}
		end = j + 1
	}
	return end, dated && fields >= 2
}

func (c *cleaner) nonBlank(from, to int) int {
	n := 0
	for i := from; i < to; i++ {
		if c.norm[i] != "" {
			n++
		}
	}
	return n
}

func (c *cleaner) lastNonBlank(from, to int) int {
	for i := to - 1; i >= from; i-- {
		if c.norm[i] != "" {
			return i
		}
	}
	return -1
}

func (c *cleaner) nextNonBlank(from, to int) int {
	for i := from; i < to && i < len(c.norm); i++ {
		if c.norm[i] != "" {
			return i
		}
	}
	return -1
}

func textItems(lines []string, from, to int) []item {
	items := make([]item, 0, to-from)
	for _, l := range lines[from:to] {
		items = append(items, item{line: l})
	}
	return items
}

func hasVisible(items []item) bool {
	for _, it := range items {
		if it.fold == nil && strings.TrimSpace(it.line) != "" {
			return true
		}
	}
	return false
}

// assemble merges folds separated only by blank lines into one marker, gives
// each marker blank lines around it, and collapses blank-line runs.
func assemble(items []item) string {
	var out []string
	blank := func() bool { return len(out) == 0 || out[len(out)-1] == "" }
	for i := 0; i < len(items); i++ {
		it := items[i]
		if it.fold == nil {
			if strings.TrimSpace(it.line) == "" {
				if !blank() {
					out = append(out, "")
				}
				continue
			}
			out = append(out, it.line)
			continue
		}
		var order []string // fold kinds in order of first appearance
		quoted := 0
		add := func(f *fold) {
			for _, k := range []struct {
				on   bool
				name string
			}{{f.signature, "signature"}, {f.quoted > 0, "quoted"}, {f.legal, "legal notice"}} {
				if k.on && !slices.Contains(order, k.name) {
					order = append(order, k.name)
				}
			}
			quoted += f.quoted
		}
		add(it.fold)
		for j := i + 1; j < len(items); j++ {
			if items[j].fold != nil {
				add(items[j].fold)
				i = j
				continue
			}
			if strings.TrimSpace(items[j].line) != "" {
				break
			}
		}
		if !blank() {
			out = append(out, "")
		}
		parts := make([]string, len(order))
		for k, name := range order {
			parts[k] = name
			if name == "quoted" {
				parts[k] = quotedLabel(quoted)
			}
		}
		out = append(out, string(Marker)+"["+strings.Join(parts, " · ")+" hidden]", "")
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	return strings.Join(out, "\n")
}

func quotedLabel(n int) string {
	if n == 1 {
		return "1 quoted message"
	}
	return strconv.Itoa(n) + " quoted messages"
}

func isQuoted(line string) bool {
	return strings.HasPrefix(strings.TrimLeft(line, " \t"), ">")
}

// normLine returns the text of a line for matching: quote markers, Markdown
// emphasis and escapes removed, surrounding space trimmed.
func normLine(line string, markdown bool) string {
	s := strings.TrimSpace(line)
	for strings.HasPrefix(s, ">") {
		s = strings.TrimSpace(s[1:])
	}
	if markdown {
		s = mdEscapeRe.ReplaceAllString(s, "$1")
		s = strings.ReplaceAll(s, "**", "")
		s = strings.ReplaceAll(s, "__", "")
		s = strings.TrimSpace(s)
	}
	return s
}

func senderName(from string) string {
	if from == "" {
		return ""
	}
	if a, err := mail.ParseAddress(from); err == nil {
		return strings.TrimSpace(a.Name)
	}
	if i := strings.Index(from, "<"); i > 0 {
		return strings.Trim(strings.TrimSpace(from[:i]), `"'`)
	}
	return ""
}

func isForwardSubject(subject string) bool {
	return forwardSubjectRe.MatchString(strings.TrimSpace(subject))
}

// invisible reports format characters mail templates use as preheader
// padding. They have no width and no meaning in a reading view.
func invisible(r rune) bool {
	switch {
	case r == 0x00AD, r == 0x034F, r == 0x061C, r == 0x115F, r == 0x1160,
		r == 0x17B4, r == 0x17B5, r == 0x180E, r == 0x3164, r == 0xFEFF,
		r == 0xFFA0, r == Marker, r == Reserved:
		return true
	case r >= 0x200B && r <= 0x200F, r >= 0x2060 && r <= 0x2064:
		return true
	}
	return false
}

func blankRune(r rune) bool { return unicode.IsSpace(r) || r == 0x2800 }

// normalize drops invisible characters and bare carriage returns, and turns
// whitespace-only lines (often runs of non-breaking spaces left by
// preheaders) into empty ones.
func normalize(text string) string {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "")
	text = strings.Map(func(r rune) rune {
		if invisible(r) {
			return -1
		}
		return r
	}, text)
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		if strings.TrimFunc(l, blankRune) == "" {
			lines[i] = ""
		}
	}
	return strings.Join(lines, "\n")
}

// stripLinkNoise removes link targets that repeat the text beside them:
// "pat@example.com<mailto:pat@example.com>", "555.010.0142<tel:…>", and the
// Markdown "[pat@example.com](mailto:pat@example.com)".
func stripLinkNoise(text string, markdown bool) string {
	text = dupMailtoRe.ReplaceAllStringFunc(text, func(m string) string {
		g := dupMailtoRe.FindStringSubmatch(m)
		target, trail := g[2]+g[3], ""
		if g[4] != "" {
			// Bare form: keep punctuation that ended the sentence.
			target = strings.TrimRight(g[4], ".,;:!)")
			trail = g[4][len(target):]
		}
		if k := strings.IndexByte(target, '?'); k >= 0 {
			target = target[:k]
		}
		if strings.EqualFold(g[1], target) {
			return g[1] + trail
		}
		return m
	})
	text = telRe.ReplaceAllString(text, "$1")
	if markdown {
		text = mdLinkRe.ReplaceAllStringFunc(text, func(m string) string {
			g := mdLinkRe.FindStringSubmatch(m)
			label, scheme, target := g[1], strings.ToLower(g[2]), g[3]
			if k := strings.IndexByte(target, '?'); k >= 0 {
				target = target[:k]
			}
			if scheme == "tel" || strings.EqualFold(label, target) {
				return label
			}
			return m
		})
	}
	return text
}

const emailPattern = `[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}`

var (
	dupMailtoRe = regexp.MustCompile(`(` + emailPattern + `)(?:\s?<mailto:([^>\s]+)>|\s?\[mailto:([^\]\s]+)\]|\s+mailto:(\S+))`)
	telRe       = regexp.MustCompile(`(\d)\s?(?:<tel:[^>\s]*>|\[tel:[^\]\s]*\])`)
	mdLinkRe    = regexp.MustCompile(`\[([^\]\n]+)\]\((?i:(mailto|tel)):([^)\s]*)\)`)
	mdEscapeRe  = regexp.MustCompile(`\\([!-/:-@\[-` + "`" + `{-~])`)

	urlRe     = regexp.MustCompile(`(?i)https?://|www\.`)
	contactRe = regexp.MustCompile(`(?i)` + emailPattern + `|https?://|www\.|\+?\d[\d\s().\-]{6,}\d|\[cid:|\[image:|!\[|tel:|mailto:`)

	valedictionRe = regexp.MustCompile(`(?i)^(best|best regards|best wishes|all the best|regards|kind regards|warm regards|warmest regards|many thanks|thanks|thanks again|thanks so much|thank you|thank you so much|thx|cheers|sincerely|sincerely yours|yours truly|talk soon|take care|abraços|abraço|abs|att|atenciosamente|obrigado|obrigada|saludos|un saludo|cordialement|viele grüße|mit freundlichen grüßen)[\s,.!—–-]*(\s+[^\s,.!?]+){0,2}[,.!]?$`)
	mobileRe      = regexp.MustCompile(`(?i)^(sent from my .{1,40}|sent from (outlook|yahoo mail|mail for windows|proton mail).*|get outlook for (ios|android).*|sent with proton mail.*|sent via .{1,40}|enviado do meu .{1,40}|enviado de meu .{1,40}|enviado desde mi .{1,40}|envoyé de mon .{1,40}|von meinem .{1,40} gesendet)$`)

	separatorRe = regexp.MustCompile(`^(_{8,}|-{8,}|={8,}|—{4,}|\*( ?\*){2,}|-( -){2,}|_( _){2,})$`)
	markerRe    = regexp.MustCompile(`(?i)^(-{2,}\s*(original message|forwarded message|mensagem original|mensagem encaminhada|mensaje original|mensaje reenviado|message d'origine|message transféré|ursprüngliche nachricht|weitergeleitete nachricht)\s*-{2,}|begin forwarded message:?|início da mensagem encaminhada:?|inicio del mensaje reenviado:?)$`)
	fromRe      = regexp.MustCompile(`(?i)^(from|de|von|van|da)\s*:\s*\S`)
	fieldRe     = regexp.MustCompile(`(?i)^(sent|date|to|cc|bcc|subject|reply-to|importance|enviado|enviada|data|para|assunto|fecha|asunto|envoyé|à|objet|gesendet|an|betreff)\s*:`)
	dateFieldRe = regexp.MustCompile(`(?i)^(sent|date|enviado|enviada|data|fecha|envoyé|gesendet)\s*:`)
	onRe        = regexp.MustCompile(`(?i)^(on|em|el|le|am|il|op|den|dne|w dniu)\s`)
	wroteRe     = regexp.MustCompile(`(?i)(wrote|escreveu|escribió|a écrit|schrieb|ha scritto|schreef|skrev|napisał|napsal|kirjoitti)\s*:$`)

	seeBelowRe       = regexp.MustCompile(`(?i)\b(see|read) (the )?(\w+ )?below\b|\bbelow for\b|\b(veja|ver|leia) abaixo\b|\bver (más )?abajo\b|\bvoir ci-dessous\b`)
	forwardMarkerRe  = regexp.MustCompile(`(?i)forward|encaminhada|reenviado|transféré|weitergeleitete`)
	forwardSubjectRe = regexp.MustCompile(`(?i)^(fwd?|fw|enc|rv|tr|wg)\s*:`)

	legalRes = []*regexp.Regexp{
		regexp.MustCompile(`(?i)confidential`),
		regexp.MustCompile(`(?i)privileged`),
		regexp.MustCompile(`(?i)intended (solely |only |exclusively )?for|intended recipient`),
		regexp.MustCompile(`(?i)received this (e-?mail|message|communication|transmission) (in error|by mistake)`),
		regexp.MustCompile(`(?i)notify (the sender|us)`),
		regexp.MustCompile(`(?i)prohibited`),
		regexp.MustCompile(`(?i)(delete|destroy) (it|this|the|all)`),
		regexp.MustCompile(`(?i)disclaimer`),
		regexp.MustCompile(`(?i)unauthori[sz]ed`),
		regexp.MustCompile(`(?i)originated from outside`),
		regexp.MustCompile(`(?i)do not click (on )?links`),
		regexp.MustCompile(`(?i)recogni[sz]e the sender`),
		regexp.MustCompile(`(?i)virus`),
	}
)
