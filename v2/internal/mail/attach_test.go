package mail

// M6-C14 test writer file: MAIL-013 (report attachment) for spec 15 s13, matrix row
// "MAIL-013 | component | attachment | CSV 10 KiB | sink part with name and type, bytes equal | M6".
//
// Package mail (internal test) so it reuses sinkSettings and tinyOpts from mail_test.go, the same
// convention as the other MAIL tests. No new production symbol is needed for MAIL-013: Attachments
// already exist in mail.go and buildMsg in send.go attaches them.
//
// Helpers are prefixed att and do not collide with mail_test.go.

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	"strings"
	"testing"

	netmail "net/mail"

	"aam/internal/testsupport/smtpsink"
)

// attLeaf is one non-multipart part of a captured mail: its file name (attachments only), its
// media type and its transfer-decoded bytes.
type attLeaf struct {
	Name      string
	MediaType string
	Data      []byte
}

// attLeaves parses a raw captured message and returns every leaf part, decoding base64 and
// quoted-printable transfer encodings and recursing into nested multipart parts.
func attLeaves(t *testing.T, raw []byte) []attLeaf {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("read captured mail: %v", err)
	}
	var out []attLeaf
	attWalk(t, msg.Header.Get("Content-Type"), msg.Header.Get("Content-Transfer-Encoding"), msg.Header.Get("Content-Disposition"), msg.Body, &out)
	return out
}

func attWalk(t *testing.T, contentType, cte, disposition string, body io.Reader, out *[]attLeaf) {
	t.Helper()
	mt, params, err := mime.ParseMediaType(contentType)
	if err != nil {
		t.Fatalf("content type %q: %v", contentType, err)
	}
	if strings.HasPrefix(mt, "multipart/") {
		mr := multipart.NewReader(body, params["boundary"])
		for {
			p, err := mr.NextPart()
			if err == io.EOF {
				return
			}
			if err != nil {
				t.Fatalf("multipart read: %v", err)
			}
			attWalk(t, p.Header.Get("Content-Type"), p.Header.Get("Content-Transfer-Encoding"), p.Header.Get("Content-Disposition"), p, out)
		}
	}
	name := ""
	if disposition != "" {
		if _, dp, err := mime.ParseMediaType(disposition); err == nil {
			name = dp["filename"]
		}
	}
	if name == "" {
		name = params["name"]
	}
	*out = append(*out, attLeaf{Name: name, MediaType: mt, Data: attDecode(t, cte, body)})
}

func attDecode(t *testing.T, cte string, r io.Reader) []byte {
	t.Helper()
	var rd io.Reader = r
	switch strings.ToLower(strings.TrimSpace(cte)) {
	case "base64":
		rd = base64.NewDecoder(base64.StdEncoding, r)
	case "quoted-printable":
		rd = quotedprintable.NewReader(r)
	}
	b, err := io.ReadAll(rd)
	if err != nil {
		t.Fatalf("decode part: %v", err)
	}
	return b
}

// attTenKiBCSV is a deterministic CSV of at least 10 KiB with the report header shape, CRLF line
// ends, a UTF-8 BOM and a non-ASCII byte sequence, so a text-mangling transfer would be caught.
func attTenKiBCSV() []byte {
	var b bytes.Buffer
	b.WriteString("\xEF\xBB\xBF")
	b.WriteString("run_id,date,scheduled_for,job,target,fy,trigger,status,status_label,status_reason,fault_code,started_at,ended_at,duration_s,files_transferred,bytes_transferred,files_deleted,planned_deletes,errors,mode\r\n")
	for i := 0; b.Len() < 10*1024; i++ {
		fmt.Fprintf(&b, "%d,2026-11-23,2026-11-23T02:00:00+05:30,backup,cloud,FY26-27,scheduled,SUCCESS,Protected,,,2026-11-23T02:00:01+05:30,2026-11-23T02:05:00+05:30,299,%d,%d,0,0,0,whole_drive\r\n", i, i%97, i*1024)
	}
	b.WriteString("Ø,last,row\r\n")
	return b.Bytes()
}

// MAIL-013: a 10 KiB CSV attached to a multipart mail arrives as a part carrying the file name and
// the media type, and its decoded bytes equal the input exactly.
func TestMAIL013_CSVAttachmentRoundTrip(t *testing.T) {
	s := smtpsink.Start(t, smtpsink.Options{
		RequireAuth: true,
		AuthUser:    "alerts@example.test",
		AuthPass:    "app-pass",
		STARTTLS:    true,
	})
	const name = "aam-weekly-2026-11-23.csv"
	csv := attTenKiBCSV()
	if len(csv) < 10*1024 {
		t.Fatalf("test input is %d bytes, want at least 10 KiB", len(csv))
	}
	res := SendWith(context.Background(), sinkSettings(s), "app-pass", Mail{
		To:      []string{"reports@example.test"},
		Subject: "[AAM Backup REPORT] Firm - Weekly backup report 2026-11-23..2026-11-30",
		Text:    "Weekly backup report attached.",
		HTML:    "<p>Weekly backup report attached.</p>",
		Attachments: []Attachment{
			{Name: name, ContentType: "text/csv", Data: csv},
		},
	}, tinyOpts)
	if res.Outcome != SENT {
		t.Fatalf("SendWith outcome = %s (err %q), want SENT", res.Outcome, res.Err)
	}
	mails := s.Mails()
	if len(mails) != 1 {
		t.Fatalf("sink captured %d mails, want 1", len(mails))
	}

	var got *attLeaf
	var names []string
	leaves := attLeaves(t, mails[0].Data)
	for i := range leaves {
		names = append(names, leaves[i].Name)
		if leaves[i].Name == name {
			got = &leaves[i]
		}
	}
	if got == nil {
		t.Fatalf("no part named %q in the captured mail; part names = %q", name, names)
	}
	if !strings.HasPrefix(got.MediaType, "text/csv") {
		t.Errorf("attachment media type = %q, want text/csv", got.MediaType)
	}
	if !bytes.Equal(got.Data, csv) {
		t.Errorf("attachment bytes differ: got %d bytes, want %d bytes", len(got.Data), len(csv))
	}
	if !strings.Contains(string(mails[0].Data), "multipart/mixed") {
		t.Errorf("expected multipart/mixed for a mail with an attachment")
	}
}
