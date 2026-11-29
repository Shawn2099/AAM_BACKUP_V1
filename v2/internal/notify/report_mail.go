package notify

import (
	"fmt"

	"aam/internal/mail"
)

// reportCSVContentType is the media type of the report CSV attachment (16 s6.8).
const reportCSVContentType = "text/csv"

// ReportAttachmentName returns the CSV attachment file name of 16 s6.8: "aam-<kind>-<periodID>.csv".
// kind is a plain string (for example "weekly" or "monthly"); periodID is opaque to notify.
func ReportAttachmentName(kind, periodID string) string {
	return fmt.Sprintf("aam-%s-%s.csv", kind, periodID)
}

// ComposeReportMail builds the ReportMail payload for SendReport from already-rendered parts (16 s6.6,
// s6.7, s6.8). The caller renders subject, html and csv; notify never imports the report package.
// The CSV becomes one attachment named by ReportAttachmentName with media type text/csv.
// Recipients are not set here: SendReport selects the reports audience (14 s6.9).
func ComposeReportMail(kind, periodID, subject, html, text string, csv []byte, runID int64) ReportMail {
	return ReportMail{
		Subject: subject,
		HTML:    html,
		Text:    text,
		Attachments: []mail.Attachment{
			{Name: ReportAttachmentName(kind, periodID), ContentType: reportCSVContentType, Data: csv},
		},
		RunID: runID,
	}
}
