package notify

import (
	"fmt"

	"aam/internal/mail"
)

// reportCSVContentType and reportPDFContentType are the media types of report attachments (16 s6.8, s6.9).
const (
	reportCSVContentType = "text/csv"
	reportPDFContentType = "application/pdf"
)

// ReportAttachmentName returns the CSV attachment file name of 16 s6.8: "aam-<kind>-<periodID>.csv".
// kind is a plain string (for example "weekly" or "monthly"); periodID is opaque to notify.
func ReportAttachmentName(kind, periodID string) string {
	return fmt.Sprintf("aam-%s-%s.csv", kind, periodID)
}

// ReportPDFName returns the PDF attachment file name of 16 s6.9: "aam-<kind>-<periodID>.pdf".
func ReportPDFName(kind, periodID string) string {
	return fmt.Sprintf("aam-%s-%s.pdf", kind, periodID)
}

// ComposeReportMail builds the ReportMail payload for SendReport from already-rendered parts (16 s6.6,
// s6.7, s6.8). The caller renders subject, html and csv; notify never imports the report package.
// The CSV becomes one attachment named by ReportAttachmentName with media type text/csv.
// Recipients are not set here: SendReport selects the reports audience (14 s6.9).
func ComposeReportMail(kind, periodID, subject, html, text string, csv []byte, runID int64) ReportMail {
	return ComposeReportMailWithPDF(kind, periodID, subject, html, text, csv, nil, runID)
}

// ComposeReportMailWithPDF builds the ReportMail payload with CSV and optional PDF attachments (16 s6.9).
func ComposeReportMailWithPDF(kind, periodID, subject, html, text string, csv, pdf []byte, runID int64) ReportMail {
	atts := []mail.Attachment{
		{Name: ReportAttachmentName(kind, periodID), ContentType: reportCSVContentType, Data: csv},
	}
	if len(pdf) > 0 {
		atts = append(atts, mail.Attachment{
			Name:        ReportPDFName(kind, periodID),
			ContentType: reportPDFContentType,
			Data:        pdf,
		})
	}
	return ReportMail{
		Subject:     subject,
		HTML:        html,
		Text:        text,
		Attachments: atts,
		RunID:       runID,
	}
}
