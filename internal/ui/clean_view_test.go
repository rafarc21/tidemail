package ui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/allisonhere/tidemail/internal/cleanview"
	"github.com/allisonhere/tidemail/internal/config"
	"github.com/allisonhere/tidemail/internal/db"
)

// Synthetic messages shaped like real noisy mail: a delimited signature over
// a Gmail-style quote, and an Outlook HTML reply with a contact block.
var (
	cleanPlainMsg = db.Message{
		ID: 1, Subject: "Re: Budget", From: "Sam Lee <sam@example.com>",
		BodyText: "Approved, go ahead.\n\nThanks,\nSam\n\n-- \nSam Lee\nHead of Ops\n+1 555 010 0199\n\nOn Mon, Nov 16, 2026 at 8:20 AM Jo Park <jo@example.com> wrote:\n> Can we raise the budget?\n",
	}
	cleanHTMLMsg = db.Message{
		ID: 2, Subject: "Re: Budget", From: "Dana Reyes <dana@example.com>",
		BodyHTML: `<div>Approved, go ahead.</div><div>D</div><br><div>Dana Reyes</div><div>Operations Lead</div><div>555.010.0142</div>` +
			`<div><a href="mailto:dana@example.com">dana@example.com</a></div><hr>` +
			`<div id="divRplyFwdMsg"><b>From:</b> Alex Kim &lt;alex@example.org&gt;<br><b>Sent:</b> Wednesday, November 18, 2026 9:41 AM<br>` +
			`<b>To:</b> Dana Reyes &lt;dana@example.com&gt;<br><b>Subject:</b> Re: Budget</div><div>Can we raise the budget?</div>`,
	}
	cleanQuietMsg = db.Message{ID: 3, Subject: "Lunch", From: "Jo Park <jo@example.com>", BodyText: "Lunch at noon?"}
)

func cleanViewModel(t *testing.T, clean bool, msgs ...db.Message) Model {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Display.CleanView = clean
	cfg.Display.ShowHeaders = false
	m := NewModel(nil, cfg, "dev", false)
	m.width = 110
	m.height = 40
	m.focused = paneContent
	m.viewport.Width = m.contentBodyWidth()
	m.viewport.Height = m.contentBodyHeight()
	m.messages = msgs
	m.filteredMessages = msgs
	m.setViewportForCurrentRow()
	return m
}

func paneText(m Model) string { return strings.Join(m.contentLines, "\n") }

func TestCleanViewIsOnByDefault(t *testing.T) {
	if !config.DefaultConfig().Display.CleanView {
		t.Fatal("clean_view should default to true")
	}
}

func TestCleanViewFoldsPlainSignatureAndQuote(t *testing.T) {
	got := ansi.Strip(cleanViewModel(t, true, cleanPlainMsg).renderMessageContent(cleanPlainMsg))
	for _, want := range []string{"Approved, go ahead.", "Thanks,", "[signature · 1 quoted message hidden]"} {
		if !strings.Contains(got, want) {
			t.Errorf("clean view lacks %q:\n%s", want, got)
		}
	}
	for _, hidden := range []string{"Head of Ops", "Can we raise the budget?"} {
		if strings.Contains(got, hidden) {
			t.Errorf("clean view still shows %q:\n%s", hidden, got)
		}
	}
}

func TestCleanViewFoldsHTMLSignatureAndQuote(t *testing.T) {
	got := ansi.Strip(cleanViewModel(t, true, cleanHTMLMsg).renderMessageContent(cleanHTMLMsg))
	for _, want := range []string{"Approved, go ahead.", "[signature · 1 quoted message hidden]"} {
		if !strings.Contains(got, want) {
			t.Errorf("clean view lacks %q:\n%s", want, got)
		}
	}
	for _, hidden := range []string{"Operations Lead", "Can we raise the budget?"} {
		if strings.Contains(got, hidden) {
			t.Errorf("clean view still shows %q:\n%s", hidden, got)
		}
	}
}

func TestFullViewConfigShowsEverything(t *testing.T) {
	got := ansi.Strip(cleanViewModel(t, false, cleanPlainMsg).renderMessageContent(cleanPlainMsg))
	if !strings.Contains(got, "Can we raise the budget?") || strings.Contains(got, "hidden]") {
		t.Fatalf("clean_view = false should render the whole body:\n%s", got)
	}
}

// Glamour renders every address as "addr mailto:addr"; the clean view shows
// the address once.
func TestCleanViewDropsMailtoDuplicates(t *testing.T) {
	msg := db.Message{ID: 4, From: "a@example.com", BodyHTML: `<p>Write to <a href="mailto:pat@example.com">pat@example.com</a> or Sam &lt;sam@example.com&gt; today.</p>`}
	got := ansi.Strip(cleanViewModel(t, true, msg).renderMessageContent(msg))
	if strings.Contains(got, "mailto:") {
		t.Fatalf("clean view repeats mailto targets:\n%s", got)
	}
	if !strings.Contains(got, "pat@example.com") || !strings.Contains(got, "<sam@example.com>") {
		t.Fatalf("clean view lost the addresses:\n%s", got)
	}
}

func TestCleanViewLeavesNoSentinels(t *testing.T) {
	for _, msg := range []db.Message{cleanPlainMsg, cleanHTMLMsg} {
		got := cleanViewModel(t, true, msg).renderMessageContent(msg)
		if strings.ContainsRune(got, cleanview.Marker) || strings.ContainsRune(got, cleanview.Reserved) {
			t.Fatalf("rendered content leaks a private-use sentinel: %q", got)
		}
	}
}

func TestFullViewKeyTogglesPerMessage(t *testing.T) {
	m := cleanViewModel(t, true, cleanPlainMsg, cleanQuietMsg)
	if strings.Contains(paneText(m), "Can we raise the budget?") {
		t.Fatal("clean view should start with the quote folded")
	}

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	m = next.(Model)
	if !strings.Contains(paneText(m), "Can we raise the budget?") {
		t.Fatalf("w should show the full message:\n%s", paneText(m))
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	m = next.(Model)
	if strings.Contains(paneText(m), "Can we raise the budget?") {
		t.Fatal("a second w should return to the clean view")
	}

	next, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	m = next.(Model)
	m.setViewportMessage(cleanQuietMsg)
	m.setViewportMessage(cleanPlainMsg)
	if strings.Contains(paneText(m), "Can we raise the budget?") {
		t.Fatal("moving to another message should restore the clean view")
	}
}

func TestContentHintShowsFullViewKey(t *testing.T) {
	m := cleanViewModel(t, true, cleanPlainMsg)
	if hint := ansi.Strip(m.renderPaneHint(paneContent)); !strings.Contains(hint, "w full") {
		t.Fatalf("content hint lacks the full-view key: %q", hint)
	}
	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'w'}})
	m = next.(Model)
	if hint := ansi.Strip(m.renderPaneHint(paneContent)); !strings.Contains(hint, "w clean") {
		t.Fatalf("content hint lacks the clean-view key: %q", hint)
	}
}

// V then y copies the whole message, so the clean view must not drop the
// folded parts from it.
func TestSelectMessageCopiesFullText(t *testing.T) {
	m := cleanViewModel(t, true, cleanPlainMsg)
	m.selectAllContentLines()
	got := m.contentSelectionText(false)
	for _, want := range []string{"Approved, go ahead.", "Head of Ops", "Can we raise the budget?"} {
		if !strings.Contains(got, want) {
			t.Errorf("select-message copy lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "hidden]") {
		t.Errorf("select-message copy includes a fold marker:\n%s", got)
	}
}

func TestReplyQuotesFullBodyInCleanView(t *testing.T) {
	m, _, _ := newOrderedModel(t, nil, "")
	m.cfg.Display.CleanView = true
	msg := cleanPlainMsg
	msg.MailboxID = m.mailboxes[0].ID
	msg.UID = 1
	m.messages = []db.Message{msg}
	m.filteredMessages = m.messages
	m.messageCursor = 0
	m.focused = paneContent
	m.setViewportForCurrentRow()

	next, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'r'}})
	m = next.(Model)
	body := m.compose.bodyInput.Value()
	for _, want := range []string{"> Head of Ops", "> > Can we raise the budget?"} {
		if !strings.Contains(body, want) {
			t.Errorf("reply quote lacks %q:\n%s", want, body)
		}
	}
}

func TestDraftPreviewIsNotCleaned(t *testing.T) {
	m := cleanViewModel(t, true, cleanQuietMsg)
	got := ansi.Strip(m.renderDraftContent(db.Draft{ID: 9, BodyText: "Hi\n\n-- \nSam Lee\n+1 555 010 0199"}))
	if !strings.Contains(got, "+1 555 010 0199") {
		t.Fatalf("draft preview folded the user's own signature:\n%s", got)
	}
}

func TestSettingsLoadsAndAppliesCleanView(t *testing.T) {
	cfg := config.DefaultConfig()
	s := newSettings(cfg, settingsUpdateState{})
	if !s.cleanView {
		t.Fatal("expected settings to load clean_view from config")
	}
	s.cleanView = false
	if next := s.ApplyTo(cfg); next.Display.CleanView {
		t.Fatal("expected ApplyTo to save clean_view = false")
	}
}

func TestSettingsViewIncludesCleanViewToggle(t *testing.T) {
	s := newSettings(config.DefaultConfig(), settingsUpdateState{})
	s.setFocusedPane(settingsPaneDetail)
	s.setFocusedField(sfCleanView)
	if v := s.View(62, 24, newManagerChrome(62, CatppuccinMocha, false)); !strings.Contains(v, "Clean reading view") {
		t.Fatal("expected settings view to contain the clean reading view toggle")
	}
}
