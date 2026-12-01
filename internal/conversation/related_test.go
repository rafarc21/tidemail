package conversation

import (
	"testing"

	"github.com/allisonhere/tidemail/internal/db"
)

// A reply sent from webmail or a phone lives only in Sent. It must join the
// inbox conversation it answers, without becoming the conversation's
// representative and without dragging unrelated Sent mail into the folder.
func TestBuildThreadsWithRelatedJoinsSentReplies(t *testing.T) {
	inbox := []db.Message{
		{ID: 1, MailboxID: 10, MessageID: "<theirs@x>", Subject: "Our website", Date: at(1)},
		{ID: 2, MailboxID: 10, MessageID: "<other@x>", Subject: "Lunch", Date: at(2)},
	}
	sent := []db.Message{
		{ID: 20, MailboxID: 11, MessageID: "<mine@x>", InReplyTo: "<THEIRS@x>", Subject: "Re: Our website", Date: at(3), Read: true},
		{ID: 21, MailboxID: 11, MessageID: "<nudge@x>", References: "<theirs@x> <mine@x>", Subject: "Re: Our website", Date: at(4), Read: true},
		{ID: 22, MailboxID: 11, MessageID: "<unrelated@x>", Subject: "Invoice", Date: at(5), Read: true},
	}
	threads := BuildThreadsWithRelated(inbox, sent)
	if len(threads) != 2 {
		t.Fatalf("threads = %d, want 2 (unrelated Sent mail must not form one): %+v", len(threads), threads)
	}
	var website Thread
	for _, th := range threads {
		if th.Count == 3 {
			website = th
		}
	}
	if website.Count != 3 {
		t.Fatalf("Sent replies did not join the conversation: %+v", threads)
	}
	if website.Representative.ID != 1 {
		t.Fatalf("representative = %d, want the folder's own message 1", website.Representative.ID)
	}
	if got := [3]int64{website.Messages[0].ID, website.Messages[1].ID, website.Messages[2].ID}; got != [3]int64{1, 20, 21} {
		t.Fatalf("members = %v, want oldest first 1, 20, 21", got)
	}
	if website.UnreadCount != 1 {
		t.Fatalf("unread = %d, want 1", website.UnreadCount)
	}
}

// Gmail files a message sent to yourself in both Inbox and Sent under one
// Message-ID. The Sent copy is the same email, not a reply, so it stays out.
func TestBuildThreadsWithRelatedDropsCopiesOfFolderMail(t *testing.T) {
	inbox := []db.Message{{ID: 1, MailboxID: 10, MessageID: "<self@x>", Date: at(1)}}
	sent := []db.Message{{ID: 20, MailboxID: 11, MessageID: "<SELF@x>", Date: at(1), Read: true}}
	threads := BuildThreadsWithRelated(inbox, sent)
	if len(threads) != 1 || threads[0].Count != 1 || threads[0].Messages[0].ID != 1 {
		t.Fatalf("a Sent copy of a folder message was added: %+v", threads)
	}
}
