package cleanview

import (
	"strings"
	"testing"
)

// show makes fold markers readable in failure output and fixtures.
func show(s string) string { return strings.ReplaceAll(s, string(Marker), "»") }

// All fixtures are synthetic. They copy the shape of real mail (Outlook
// threads, Gmail quotes, contact-block signatures, legal footers, preheader
// junk) without any real message content.
func TestClean(t *testing.T) {
	cases := []struct {
		name string
		in   string
		opts Options
		want string
	}{
		{
			name: "dash-dash signature delimiter",
			in:   "Can you send the deck by Friday?\n\nThanks,\nSam\n\n-- \nSam Lee\nHead of Ops, Example Co\n+1 555 010 0199\nhttps://example.com",
			want: "Can you send the deck by Friday?\n\nThanks,\nSam\n\n»[signature hidden]",
		},
		{
			name: "mobile signature line",
			in:   "Sounds good, see you then.\n\nSent from my iPhone",
			want: "Sounds good, see you then.\n\n»[signature hidden]",
		},
		{
			name: "outlook thread with contact-block signature",
			opts: Options{Sender: "Dana Reyes <dana@example.com>", Subject: "Re: Spring promo"},
			in: `Hi Alex - Hope the week is going well!

Could the workflow add the kit to every qualifying order?

Glad to set up a quick call if that helps.

D

Dana Reyes
Operations Lead
555.010.0142
dana@example.com
[cid:0b1e2d3c-1111-2222-3333-444455556666]

Example Footwear I The Example Brand I Example – My Store<https://example.com/>



Watch our customer stories on YouTube

Example Testimonial<https://www.youtube.com/watch?v=abc123>

________________________________
From: Alex Kim <alex@example.org>
Sent: Wednesday, November 18, 2026 9:41 AM
To: Dana Reyes <dana@example.com>
Subject: Re: Spring promo

So nothing else is needed from my side, correct?

On Mon, Nov 16, 2026 at 8:20 AM Pat Moss <pat@example.com<mailto:pat@example.com>> wrote:
The matrix file has been validated.

________________________________
From: Dana Reyes <dana@example.com>
Sent: Monday, November 16, 2026 3:05 PM
To: Alex Kim <alex@example.org<mailto:alex@example.org>>
Subject: Re: Spring promo

Requirements below.`,
			want: "Hi Alex - Hope the week is going well!\n\nCould the workflow add the kit to every qualifying order?\n\nGlad to set up a quick call if that helps.\n\nD\n\n»[signature · 3 quoted messages hidden]",
		},
		{
			name: "gmail attribution with nested quote",
			in:   "Will do, thanks.\n\nOn Mon, Nov 16, 2026 at 8:20 AM Sam Lee <sam@example.com> wrote:\n> Can you check the numbers?\n>\n> On Sun, Nov 15, 2026 at 9:00 AM Jo Park <jo@example.com> wrote:\n>> First draft attached.",
			want: "Will do, thanks.\n\n»[2 quoted messages hidden]",
		},
		{
			name: "attribution wrapped across two lines",
			in:   "Approved.\n\nOn Mon, Nov 16, 2026 at 8:20 AM Sam Lee <\nsam@example.com> wrote:\n\n> Please approve the budget.",
			want: "Approved.\n\n»[1 quoted message hidden]",
		},
		{
			name: "portuguese attribution",
			in:   "Combinado!\n\nEm seg., 16 de nov. de 2026 às 08:20, Ana Souza <ana@example.com> escreveu:\n> Podemos falar amanhã?",
			want: "Combinado!\n\n»[1 quoted message hidden]",
		},
		{
			name: "original message marker",
			in:   "Confirmed for Tuesday.\n\n-----Original Message-----\nFrom: Jo Park <jo@example.com>\nSent: Monday, November 23, 2026 9:00 AM\nTo: Sam Lee <sam@example.com>\nSubject: Meeting\n\nDoes Tuesday work?",
			want: "Confirmed for Tuesday.\n\n»[1 quoted message hidden]",
		},
		{
			name: "inline replies stay visible",
			in:   "On Mon, Nov 16, 2026, Sam Lee wrote:\n> Is the API ready?\nYes, deployed this morning.\n> And the docs?\nStill in review.",
			want: "On Mon, Nov 16, 2026, Sam Lee wrote:\n> Is the API ready?\nYes, deployed this morning.\n> And the docs?\nStill in review.",
		},
		{
			name: "reply below a quote stays visible",
			in:   "> Is the API ready?\n\nYes, deployed this morning.",
			want: "> Is the API ready?\n\nYes, deployed this morning.",
		},
		{
			name: "forward without comment keeps forwarded message",
			in:   "---------- Forwarded message ---------\nFrom: Jo Park <jo@example.com>\nDate: Sun, Nov 15, 2026 at 9:00 AM\nSubject: Launch plan\nTo: Sam Lee <sam@example.com>\n\nHere is the launch plan for next week.\n\nOn Sun, Nov 22, 2026 at 8:00 PM Sam Lee <sam@example.com> wrote:\n> Can you share the plan?",
			want: "---------- Forwarded message ---------\nFrom: Jo Park <jo@example.com>\nDate: Sun, Nov 15, 2026 at 9:00 AM\nSubject: Launch plan\nTo: Sam Lee <sam@example.com>\n\nHere is the launch plan for next week.\n\n»[1 quoted message hidden]",
		},
		{
			name: "outlook forward keeps the forwarded message",
			opts: Options{Subject: "Fw: Photos of new samples"},
			in:   "See below - looking great!\n\n________________________________\nFrom: Jo Park <jo@example.com>\nSent: Monday, November 23, 2026 9:00 AM\nTo: Dana Reyes <dana@example.com>\nSubject: Photos of new samples\n\nPhotos attached. The stitching came out clean.\n\n________________________________\nFrom: Dana Reyes <dana@example.com>\nSent: Sunday, November 22, 2026 8:00 PM\nTo: Jo Park <jo@example.com>\nSubject: Samples\n\nAny update on samples?",
			want: "See below - looking great!\n\n________________________________\nFrom: Jo Park <jo@example.com>\nSent: Monday, November 23, 2026 9:00 AM\nTo: Dana Reyes <dana@example.com>\nSubject: Photos of new samples\n\nPhotos attached. The stitching came out clean.\n\n»[1 quoted message hidden]",
		},
		{
			name: "legal disclaimer after sign-off",
			in:   "Invoice attached for November.\n\nBest regards,\nJo\n\nCONFIDENTIALITY NOTICE: This email and any attachments are intended solely for the named recipient and may contain privileged information. If you have received this email in error, please notify the sender and delete it.",
			want: "Invoice attached for November.\n\nBest regards,\nJo\n\n»[legal notice hidden]",
		},
		{
			name: "external sender banner",
			in:   "CAUTION: This email originated from outside of the organization. Do not click links or open attachments unless you recognize the sender and know the content is safe.\n\nHi team, the report is ready.",
			want: "»[legal notice hidden]\n\nHi team, the report is ready.",
		},
		{
			name: "plain-text link noise",
			in:   "Write to pat@example.com<mailto:pat@example.com> or call 555.010.0142<tel:(555)%20010-0142>.\nAlso jo@example.com [mailto:jo@example.com] and sam@example.com mailto:sam@example.com",
			want: "Write to pat@example.com or call 555.010.0142.\nAlso jo@example.com and sam@example.com",
		},
		{
			name: "markdown link noise",
			opts: Options{Markdown: true},
			in:   "Mail [pat@example.com](mailto:pat@example.com) or [555.010.0142](tel:+15550100142).",
			want: "Mail pat@example.com or 555.010.0142.",
		},
		{
			name: "zero-width preheader junk",
			in:   "\u200c\u200b\u200d\u200e\u200f\ufeff\u00a0\u034f\u200c\u200b\u00a0\n\n\n\nNew device\u200b login detected.\n\n\n\nIf that was you, no action is needed.",
			want: "New device login detected.\n\nIf that was you, no action is needed.",
		},
		{
			name: "fully quoted message stays visible",
			in:   "> Is the API ready?\n> Please confirm.",
			want: "> Is the API ready?\n> Please confirm.",
		},
		{
			name: "signature-only message stays visible",
			opts: Options{Sender: "Sam Lee <sam@example.com>"},
			in:   "Sam Lee\nHead of Ops\n+1 555 010 0199",
			want: "Sam Lee\nHead of Ops\n+1 555 010 0199",
		},
		{
			name: "request with phone number and no sign-off stays visible",
			opts: Options{Sender: "Sam Lee <sam@example.com>"},
			in:   "I reviewed the contract and it looks fine to me overall.\n\nPlease call me at 555-010-0199 tomorrow\nSam",
			want: "I reviewed the contract and it looks fine to me overall.\n\nPlease call me at 555-010-0199 tomorrow\nSam",
		},
		{
			name: "prose after a sign-off word stays visible",
			in:   "Thanks!\n\nAlso, the deadline moved to Friday, so please plan accordingly and tell the team.",
			want: "Thanks!\n\nAlso, the deadline moved to Friday, so please plan accordingly and tell the team.",
		},
		{
			name: "markdown outlook reply from html",
			opts: Options{Sender: "Dana Reyes <dana@example.com>", Markdown: true},
			in:   "Thanks for the quick turnaround.\n\nD\n\nDana Reyes\n\nOperations Lead\n\n555.010.0142\n\ndana@example.com\n\n* * *\n\n> **From:** Alex Kim <alex@example.org>\n>\n> **Sent:** Wednesday, November 18, 2026 9:41 AM\n>\n> **To:** Dana Reyes <dana@example.com>\n>\n> **Subject:** Re: Spring promo\n\nSo nothing else is needed from my side, correct?",
			want: "Thanks for the quick turnaround.\n\nD\n\n»[signature · 1 quoted message hidden]",
		},
		{
			name: "markdown gmail signature and quote",
			opts: Options{Markdown: true},
			in:   "Sounds good.\n\n\\-\\-\n\nSam Lee\n\nHead of Ops\n\nsam@example.com\n\nOn Mon, Nov 16, 2026 at 8:20 AM Sam Lee < sam@example.com \\> wrote:\n\n> Can we move the call?\n>\n> Thanks",
			want: "Sounds good.\n\n»[signature · 1 quoted message hidden]",
		},
		{
			name: "markdown apple mail quote with mobile signature",
			opts: Options{Markdown: true},
			in:   "Sounds good.\n\nSent from my iPhone\n\n> On Nov 16, 2026, at 08:20, Sam <sam@example.com> wrote:\n>\n> Can we move?",
			want: "Sounds good.\n\n»[signature · 1 quoted message hidden]",
		},
		{
			name: "valediction with name then contact block",
			in:   "The files are uploaded.\n\nBest,\nRafa\n\nRafa Example\nFounder, Example Labs\nhttps://example.com\n+55 11 5555 0100",
			want: "The files are uploaded.\n\nBest,\nRafa\n\n»[signature hidden]",
		},
		{
			name: "name after a blank line under a sign-off stays visible",
			in:   "Approved, go ahead.\n\nThank you!\n\nB\n\nBea Example\nOperations Lead\n555.010.0142\nbea@example.com",
			want: "Approved, go ahead.\n\nThank you!\n\nB\n\n»[signature hidden]",
		},
		{
			name: "markdown footer in a code fence folds with its fence",
			opts: Options{Sender: "Acme Foods <help@example.com>", Markdown: true},
			in:   "Your access code is 4821.\n\n```\nAcme Foods S.A.U\n----------\nEmail: help@example.com\nAddress: 1 Example St\n\n```",
			want: "Your access code is 4821.\n\n»[signature hidden]",
		},
		{
			name: "short valediction and name only stay visible",
			in:   "The files are uploaded.\n\nBest,\nRafa",
			want: "The files are uploaded.\n\nBest,\nRafa",
		},
		{
			name: "prose that mentions confidentiality stays visible",
			in:   "Draft attached.\n\nPlease keep the draft confidential. Unauthorized sharing could hurt our negotiation with the vendor next week, so keep it internal.",
			want: "Draft attached.\n\nPlease keep the draft confidential. Unauthorized sharing could hurt our negotiation with the vendor next week, so keep it internal.",
		},
		{
			name: "short lines after a sign-off without contact details stay visible",
			in:   "Can you review the PR?\n\nThanks,\nJo\n\nSee you at standup\nBring the notes",
			want: "Can you review the PR?\n\nThanks,\nJo\n\nSee you at standup\nBring the notes",
		},
		{
			name: "sentence after a sign-off stays visible",
			in:   "Thanks!\n\nThe venue changed to the main office downtown today.\nCall 555-010-0199 if lost",
			want: "Thanks!\n\nThe venue changed to the main office downtown today.\nCall 555-010-0199 if lost",
		},
		{
			name: "inline replies under a reply line stay visible",
			in:   "Answers inline.\n\nOn Mon, Nov 16, 2026, Sam Lee wrote:\n> Is the API ready?\nYes, deployed this morning.\n> And the docs?\nStill in review.",
			want: "Answers inline.\n\nOn Mon, Nov 16, 2026, Sam Lee wrote:\n> Is the API ready?\nYes, deployed this morning.\n> And the docs?\nStill in review.",
		},
		{
			name: "opening thanks is not a sign-off",
			opts: Options{Sender: "tim example <tim@example.com>"},
			in:   "Thanks Jordan\n\nLooks great!!\n\nTim Example  CEO\nExample Global LLC\n100 Example Ave\nSpringfield, ST 00000\n+1 555 010 0199",
			want: "Thanks Jordan\n\nLooks great!!\n\n»[signature hidden]",
		},
		{
			name: "see below keeps the message it points to",
			in:   "Tim,\n\nSee below.\n\n________________________________\nFrom: Jo Park <jo@example.com>\nSent: Monday, November 23, 2026 9:00 AM\nTo: Sam Lee <sam@example.com>\nSubject: Weekly update\n\nSales are up 4% this week.\n\n________________________________\nFrom: Sam Lee <sam@example.com>\nSent: Sunday, November 22, 2026 8:00 PM\nTo: Jo Park <jo@example.com>\nSubject: Weekly update\n\nAny numbers yet?",
			want: "Tim,\n\nSee below.\n\n________________________________\nFrom: Jo Park <jo@example.com>\nSent: Monday, November 23, 2026 9:00 AM\nTo: Sam Lee <sam@example.com>\nSubject: Weekly update\n\nSales are up 4% this week.\n\n»[1 quoted message hidden]",
		},
		{
			name: "message that is only a signature block stays visible",
			in:   "-- \nSam Lee\n+1 555 010 0199",
			want: "-- \nSam Lee\n+1 555 010 0199",
		},
		{
			name: "empty mobile reply shows the quote it answers",
			in:   "Sent from my iPhone\n\nOn Mon, Nov 16, 2026 at 8:20 AM Jo Park <jo@example.com> wrote:\n> Who owns the budget?",
			want: "»[signature hidden]\n\nOn Mon, Nov 16, 2026 at 8:20 AM Jo Park <jo@example.com> wrote:\n> Who owns the budget?",
		},
		{
			name: "signature-only reply shows the quote it answers",
			opts: Options{Sender: "Sam Lee <sam@example.com>"},
			in:   "Sam Lee\nHead of Ops\n+1 555 010 0199\n\nOn Mon, Nov 16, 2026 at 8:20 AM Jo Park <jo@example.com> wrote:\n> Who owns the budget?",
			want: "»[signature hidden]\n\nOn Mon, Nov 16, 2026 at 8:20 AM Jo Park <jo@example.com> wrote:\n> Who owns the budget?",
		},
		{
			name: "message without noise is unchanged",
			in:   "Lunch at noon?\n\n- tacos\n- pizza",
			want: "Lunch at noon?\n\n- tacos\n- pizza",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := show(Clean(tc.in, tc.opts))
			if got != tc.want {
				t.Errorf("Clean() mismatch\n--- got ---\n%s\n--- want ---\n%s", got, tc.want)
			}
		})
	}
}

func TestCleanStripsSentinelsFromInput(t *testing.T) {
	got := Clean("a"+string(Marker)+"b"+string(Reserved)+"c", Options{})
	if got != "abc" {
		t.Fatalf("Clean() = %q, want sentinels removed", got)
	}
}

// The HTML reader marks image positions with other private-use runes; they
// must pass through untouched.
func TestCleanKeepsOtherPrivateUseRunes(t *testing.T) {
	in := "Photo:\n\n" + string(rune(0xE000)) + "I0" + string(rune(0xE001))
	if got := Clean(in, Options{Markdown: true}); got != in {
		t.Fatalf("Clean() = %q, want %q", got, in)
	}
}

// A bare carriage return is dropped, as the reader's sanitizer does, so it
// cannot split one line into two.
func TestCleanDropsBareCarriageReturn(t *testing.T) {
	if got := Clean("  first\r\n  second\rOVERWRITE", Options{}); got != "  first\n  secondOVERWRITE" {
		t.Fatalf("Clean() = %q", got)
	}
}

func TestFoldLabel(t *testing.T) {
	line := "  " + string(Marker) + "[signature hidden]"
	prefix, label, ok := FoldLabel(line)
	if !ok || prefix != "  " || label != "[signature hidden]" {
		t.Fatalf("FoldLabel(%q) = %q, %q, %v", line, prefix, label, ok)
	}
	if _, _, ok := FoldLabel("plain text"); ok {
		t.Fatal("FoldLabel matched a line without a marker")
	}
}
