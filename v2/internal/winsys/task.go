package winsys

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"strings"
	"time"
	"unicode/utf16"
)

// BuildTaskXML builds a UTF-16LE + BOM Windows Task Scheduler XML for spec.
func BuildTaskXML(spec TaskSpec) []byte {
	every := formatISODuration(spec.Every)
	bootDelay := formatISODuration(spec.BootDelay)
	timeLimit := formatISODuration(spec.TimeLimit)
	startBoundary := spec.StartBoundary.Format("2006-01-02T15:04:05")

	var sb strings.Builder
	sb.WriteString(`<?xml version="1.0" encoding="UTF-16"?>` + "\r\n")
	sb.WriteString(`<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">` + "\r\n")
	sb.WriteString(`  <Triggers>` + "\r\n")
	sb.WriteString(`    <BootTrigger>` + "\r\n")
	sb.WriteString(`      <Enabled>true</Enabled>` + "\r\n")
	if bootDelay != "" {
		sb.WriteString(`      <Delay>` + xmlEscape(bootDelay) + `</Delay>` + "\r\n")
	}
	sb.WriteString(`    </BootTrigger>` + "\r\n")
	sb.WriteString(`    <TimeTrigger>` + "\r\n")
	sb.WriteString(`      <StartBoundary>` + xmlEscape(startBoundary) + `</StartBoundary>` + "\r\n")
	sb.WriteString(`      <Enabled>true</Enabled>` + "\r\n")
	if every != "" {
		sb.WriteString(`      <Repetition><Interval>` + xmlEscape(every) + `</Interval><StopAtDurationEnd>false</StopAtDurationEnd></Repetition>` + "\r\n")
	}
	sb.WriteString(`    </TimeTrigger>` + "\r\n")
	sb.WriteString(`  </Triggers>` + "\r\n")
	sb.WriteString(`  <Principals><Principal id="Author"><UserId>S-1-5-18</UserId><RunLevel>HighestAvailable</RunLevel></Principal></Principals>` + "\r\n")
	sb.WriteString(`  <Settings>` + "\r\n")
	sb.WriteString(`    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>` + "\r\n")
	sb.WriteString(`    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>` + "\r\n")
	sb.WriteString(`    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>` + "\r\n")
	sb.WriteString(`    <StartWhenAvailable>true</StartWhenAvailable>` + "\r\n")
	if timeLimit != "" {
		sb.WriteString(`    <ExecutionTimeLimit>` + xmlEscape(timeLimit) + `</ExecutionTimeLimit>` + "\r\n")
	}
	sb.WriteString(`    <Enabled>true</Enabled>` + "\r\n")
	sb.WriteString(`  </Settings>` + "\r\n")
	sb.WriteString(`  <Actions Context="Author"><Exec><Command>` + xmlEscape(spec.Exe) + `</Command>`)
	if len(spec.Args) > 0 {
		sb.WriteString(`<Arguments>` + xmlEscape(strings.Join(spec.Args, " ")) + `</Arguments>`)
	}
	sb.WriteString(`</Exec></Actions>` + "\r\n")
	sb.WriteString(`</Task>` + "\r\n")

	return encodeUTF16LEBOM(sb.String())
}

func encodeUTF16LEBOM(s string) []byte {
	u16 := utf16.Encode([]rune(s))
	out := make([]byte, 2+len(u16)*2)
	out[0], out[1] = 0xFF, 0xFE
	for i, v := range u16 {
		out[2+i*2] = byte(v)
		out[2+i*2+1] = byte(v >> 8)
	}
	return out
}

func decodeUTF16IfBOM(b []byte) []byte {
	if len(b) >= 2 && b[0] == 0xFF && b[1] == 0xFE {
		u16 := make([]uint16, (len(b)-2)/2)
		for i := range u16 {
			u16[i] = uint16(b[2+i*2]) | uint16(b[2+i*2+1])<<8
		}
		return []byte(string(utf16.Decode(u16)))
	}
	return b
}

type xmlTask struct {
	Triggers struct {
		BootTrigger struct {
			Delay string `xml:"Delay"`
		} `xml:"BootTrigger"`
		TimeTrigger struct {
			Repetition struct {
				Interval string `xml:"Interval"`
			} `xml:"Repetition"`
		} `xml:"TimeTrigger"`
	} `xml:"Triggers"`
	Principals struct {
		Principal struct {
			UserID string `xml:"UserId"`
		} `xml:"Principal"`
	} `xml:"Principals"`
	Settings struct {
		Enabled                 *bool  `xml:"Enabled"`
		MultipleInstancesPolicy string `xml:"MultipleInstancesPolicy"`
	} `xml:"Settings"`
	Actions struct {
		Exec struct {
			Command   string `xml:"Command"`
			Arguments string `xml:"Arguments"`
		} `xml:"Exec"`
	} `xml:"Actions"`
}

// ParseTaskXML parses Task Scheduler XML (UTF-8 or UTF-16LE BOM).
func ParseTaskXML(b []byte) (TaskInfo, error) {
	utf8 := decodeUTF16IfBOM(b)
	utf8 = bytes.ReplaceAll(utf8, []byte(`encoding="UTF-16"`), []byte(`encoding="UTF-8"`))
	var xt xmlTask
	if err := xml.Unmarshal(utf8, &xt); err != nil {
		return TaskInfo{}, err
	}
	enabled := true
	if xt.Settings.Enabled != nil {
		enabled = *xt.Settings.Enabled
	}
	return TaskInfo{
		Exists:         true,
		Enabled:        enabled,
		User:           xt.Principals.Principal.UserID,
		RepeatEvery:    parseISODuration(xt.Triggers.TimeTrigger.Repetition.Interval),
		BootDelay:      parseISODuration(xt.Triggers.BootTrigger.Delay),
		MultiplePolicy: xt.Settings.MultipleInstancesPolicy,
		ExecPath:       xt.Actions.Exec.Command,
		Args:           xt.Actions.Exec.Arguments,
	}, nil
}

func formatISODuration(d time.Duration) string {
	if d <= 0 {
		return ""
	}
	secs := int(d.Seconds())
	if secs%60 == 0 {
		return fmt.Sprintf("PT%dM", secs/60)
	}
	return fmt.Sprintf("PT%dS", secs)
}

func parseISODuration(s string) time.Duration {
	s = strings.TrimSpace(strings.ToUpper(s))
	if !strings.HasPrefix(s, "PT") {
		return 0
	}
	s = strings.TrimPrefix(s, "PT")
	if strings.HasSuffix(s, "M") {
		var m int
		_, _ = fmt.Sscanf(s, "%dM", &m)
		return time.Duration(m) * time.Minute
	}
	if strings.HasSuffix(s, "S") {
		var sec int
		_, _ = fmt.Sscanf(s, "%dS", &sec)
		return time.Duration(sec) * time.Second
	}
	return 0
}

func xmlEscape(s string) string {
	var buf bytes.Buffer
	_ = xml.EscapeText(&buf, []byte(s))
	return buf.String()
}
