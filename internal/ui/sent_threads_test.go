package ui

import (
	"errors"
	"testing"
	"time"

	"github.com/allisonhere/tidemail/internal/config"
	"github.com/allisonhere/tidemail/internal/db"
	tea "github.com/charmbracelet/bubbletea"
)

// newSentThreadsModel is one push account (sync_minutes = 0, as Gmail users
// run it) with an Inbox and a Gmail-style Sent folder.
func newSentThreadsModel(t *testing.T) (m Model, database *db.DB, inbox, sent int64) {
	t.Helper()
	cfg := config.DefaultConfig()
	cfg.Accounts = []config.AccountConfig{{Name: "Work", IMAPHost: "imap.example.com", SyncMinutes: 0}}
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	accID, err := database.AddAccount("", "Work", "")
	if err != nil {
		t.Fatal(err)
	}
	inboxMB := db.Mailbox{AccountID: accID, Name: "INBOX", Delimiter: "/"}
	sentMB := db.Mailbox{AccountID: accID, Name: "[Gmail]/Sent Mail", Delimiter: "/", Flags: []string{`\Sent`}}
	if inboxMB.ID, err = database.UpsertMailbox(inboxMB); err != nil {
		t.Fatal(err)
	}
	if sentMB.ID, err = database.UpsertMailbox(sentMB); err != nil {
		t.Fatal(err)
	}
	m = NewModel(database, cfg, "dev", false)
	m.accounts = []db.Account{{ID: accID, Name: "Work"}}
	m.mailboxes = []db.Mailbox{inboxMB, sentMB}
	return m, database, inboxMB.ID, sentMB.ID
}

// Replies sent from webmail, a phone, or the Gmail API touch only Sent, which
// push and the timers never watch. Every inbox sync — launch, timer, IDLE
// nudge, or `s` — must refresh Sent behind it so those replies reach the
// cache.
func TestInboxSyncRefreshesTheAccountsSentFolder(t *testing.T) {
	for _, manual := range []bool{false, true} {
		m, _, inbox, sent := newSentThreadsModel(t)
		next, _ := m.Update(MailboxSyncedMsg{MailboxID: inbox, Manual: manual})
		if !next.(Model).syncing[sent] {
			t.Fatalf("manual=%v: an inbox sync did not refresh Sent", manual)
		}
	}
}

func TestSentRefreshFollowsOnlySuccessfulInboxSyncs(t *testing.T) {
	m, _, inbox, sent := newSentThreadsModel(t)
	next, _ := m.Update(MailboxSyncedMsg{MailboxID: inbox, Err: errors.New("connection reset")})
	if next.(Model).syncing[sent] {
		t.Fatal("a failed inbox sync must not queue Sent behind it")
	}
	next, _ = m.Update(MailboxSyncedMsg{MailboxID: sent})
	if next.(Model).syncing[sent] {
		t.Fatal("a Sent sync must not queue itself again")
	}
}

// selectMailbox puts the sidebar cursor on a mailbox, as clicking it would.
func selectMailbox(t *testing.T, m *Model, mailboxID int64) {
	t.Helper()
	m.rebuildSidebar()
	for i, row := range m.sidebarRows {
		if row.kind == rowKindMailbox && row.mailboxID == mailboxID {
			m.sidebarCursor = i
			return
		}
	}
	t.Fatalf("mailbox %d has no sidebar row", mailboxID)
}

// collectMsgs runs a command tree the way the runtime would and returns the
// messages it produced. Timers (status clears, spinners) are cut off.
func collectMsgs(cmd tea.Cmd) []tea.Msg {
	if cmd == nil {
		return nil
	}
	done := make(chan tea.Msg, 1)
	go func() { done <- cmd() }()
	var msg tea.Msg
	select {
	case msg = <-done:
	case <-time.After(500 * time.Millisecond):
		return nil
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		var out []tea.Msg
		for _, child := range batch {
			out = append(out, collectMsgs(child)...)
		}
		return out
	}
	return []tea.Msg{msg}
}

// The reported bug: a reply sent from the Gmail API on 2026-11-30 sat in
// [Gmail]/Sent Mail, cached, yet the Inbox conversation never showed it. A
// folder's conversations must carry the account's own replies from Sent.
func TestInboxConversationShowsTheOwnReplyFromSent(t *testing.T) {
	m, database, inbox, sent := newSentThreadsModel(t)
	base := time.Date(2026, 11, 30, 15, 0, 0, 0, time.UTC)
	for _, msg := range []db.Message{
		{MailboxID: inbox, UID: 1, MessageID: "<theirs@hm3.com>", Subject: "Our website", From: "Marsha <marsha@example.com>", Date: base},
		{MailboxID: sent, UID: 7, MessageID: "<mine@mail.gmail.com>", InReplyTo: "<theirs@hm3.com>", References: "<theirs@hm3.com>",
			Subject: "Re: Our website", From: "Rafael <rafael@example.com>", Date: base.Add(48 * time.Minute), Read: true, BodyText: "Sounds good."},
		{MailboxID: sent, UID: 8, MessageID: "<unrelated@mail.gmail.com>", Subject: "Invoice", From: "Rafael <rafael@example.com>", Date: base.Add(time.Hour), Read: true},
	} {
		if err := database.UpsertMessage(msg); err != nil {
			t.Fatal(err)
		}
	}
	m.cfg.Display.ThreadedConversations = true
	selectMailbox(t, &m, inbox)

	loaded, ok := m.loadMailboxMessagesCmd(inbox)().(MessagesLoadedMsg)
	if !ok || loaded.Err != nil {
		t.Fatalf("load: %+v", loaded)
	}
	if len(loaded.Related) != 1 || loaded.Related[0].MessageID != "<mine@mail.gmail.com>" || loaded.Related[0].BodyText != "Sounds good." {
		t.Fatalf("related Sent rows = %+v, want only the full reply", loaded.Related)
	}

	next, _ := m.Update(loaded)
	m = next.(Model)
	if len(m.messageThreads) != 1 || m.messageThreads[0].Count != 2 {
		t.Fatalf("threads = %+v, want the inbox message and the reply together", m.messageThreads)
	}
	if rep := m.messageThreads[0].Representative; rep.MailboxID != inbox {
		t.Fatalf("representative from mailbox %d; the parent row must stay the Inbox email", rep.MailboxID)
	}
	m.messageCursor = 0
	if !m.toggleCurrentConversation() {
		t.Fatal("the conversation should expand")
	}
	var shown []string
	for i := 0; i < m.activeMessageRowCount(); i++ {
		shown = append(shown, m.rowMessage(i).MessageID)
	}
	if len(shown) != 2 || shown[1] != "<mine@mail.gmail.com>" {
		t.Fatalf("expanded rows = %v, want the reply under the Inbox email", shown)
	}

	m.cfg.Display.ThreadedConversations = false
	m.applyFilter()
	if m.activeMessageRowCount() != 1 || m.rowMessage(0).MailboxID != inbox {
		t.Fatal("with grouping off, Sent mail must not appear in the Inbox list")
	}
}

// Sent finishes syncing after the inbox, so the open folder has to reload
// for a newly fetched reply to appear.
func TestSentSyncReloadsTheOpenFolder(t *testing.T) {
	m, _, inbox, sent := newSentThreadsModel(t)
	selectMailbox(t, &m, inbox)
	_, cmd := m.Update(MailboxSyncedMsg{MailboxID: sent})
	for _, msg := range collectMsgs(cmd) {
		if loaded, ok := msg.(MessagesLoadedMsg); ok && loaded.MailboxID == inbox {
			return
		}
	}
	t.Fatal("finishing a Sent sync did not reload the open Inbox")
}

// The Sent refresh is background work the user never asked for: if it fails
// while they read another folder, the failure goes to fetch.log, not the
// status line.
func TestFailedSentRefreshStaysOffTheStatusLine(t *testing.T) {
	m, _, inbox, sent := newSentThreadsModel(t)
	selectMailbox(t, &m, inbox)
	m.cfg.Accounts = nil // the Sent sync now fails before dialing
	_, cmd := m.Update(MailboxSyncedMsg{MailboxID: inbox})
	var failed *MailboxSyncedMsg
	for _, msg := range collectMsgs(cmd) {
		if synced, ok := msg.(MailboxSyncedMsg); ok && synced.MailboxID == sent {
			failed = &synced
		}
	}
	if failed == nil || failed.Err == nil {
		t.Fatalf("expected the Sent refresh to fail, got %+v", failed)
	}
	m.statusMsg, m.statusErr = "", false
	next, _ := m.Update(*failed)
	if got := next.(Model); got.statusErr {
		t.Fatalf("background Sent failure surfaced: %q", got.statusMsg)
	}
}
