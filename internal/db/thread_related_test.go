package db

import (
	"reflect"
	"sort"
	"testing"
	"time"
)

// Threading a folder against Sent reads every cached Sent row on each load, so
// the query returns header-only rows, and only from the folders asked for.
func TestListMessageHeadersReadsOnlyTheGivenFoldersWithoutBodies(t *testing.T) {
	d := newTestDB(t)
	acc, _ := d.AddAccount("", "Work", "")
	mk := func(name string, flags ...string) int64 {
		id, err := d.UpsertMailbox(Mailbox{AccountID: acc, Name: name, Delimiter: "/", Flags: flags})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	inbox, sent, archive := mk("INBOX"), mk("Sent", `\Sent`), mk("Archive")
	for i, mb := range []int64{inbox, sent, sent, archive} {
		uid := uint32(i + 1)
		if err := d.UpsertMessage(Message{MailboxID: mb, UID: uid, MessageID: "<m" + string(rune('0'+uid)) + "@x>",
			InReplyTo: "<parent@x>", References: "<root@x> <parent@x>", Subject: "s", From: "a@x", To: "b@y",
			BodyText: "BODY", BodyHTML: "<b>HTML</b>", Date: time.Unix(1000, 0)}); err != nil {
			t.Fatal(err)
		}
	}
	msgs, err := d.ListMessageHeaders([]int64{sent, archive})
	if err != nil {
		t.Fatal(err)
	}
	var got []int64
	for _, m := range msgs {
		got = append(got, m.MailboxID)
		if m.BodyText != "" || m.BodyHTML != "" || m.Headers != "" {
			t.Fatalf("header row carries body data: %+v", m)
		}
		if m.ID == 0 || m.MessageID == "" || m.InReplyTo == "" || m.References == "" || m.Date.IsZero() {
			t.Fatalf("header row missing threading data: %+v", m)
		}
	}
	sort.Slice(got, func(i, j int) bool { return got[i] < got[j] })
	if !reflect.DeepEqual(got, []int64{sent, sent, archive}) {
		t.Fatalf("header rows from mailboxes %v, want only Sent and Archive", got)
	}
	if none, err := d.ListMessageHeaders(nil); err != nil || len(none) != 0 {
		t.Fatalf("no folders should read nothing: %v, %v", none, err)
	}
}

// The sync and the thread view must pick the very folder delivery files sent
// copies into: the \Sent flag first, then a conventional name.
func TestSentMailboxPrefersSpecialUseThenName(t *testing.T) {
	byName := Mailbox{ID: 2, Name: "[Gmail]/Sent Mail"}
	flagged := Mailbox{ID: 3, Name: "Postausgang", Flags: []string{`\Sent`}}
	if got, ok := SentMailbox([]Mailbox{{ID: 1, Name: "INBOX"}, byName, flagged}); !ok || got.ID != 3 {
		t.Fatalf("got %+v, %v; want the \\Sent-flagged folder", got, ok)
	}
	if got, ok := SentMailbox([]Mailbox{{ID: 1, Name: "INBOX"}, byName}); !ok || got.ID != 2 {
		t.Fatalf("got %+v, %v; want the name fallback", got, ok)
	}
	if _, ok := SentMailbox([]Mailbox{{ID: 1, Name: "INBOX"}}); ok {
		t.Fatal("an account without a Sent folder has none")
	}
}
