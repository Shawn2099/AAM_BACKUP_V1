package rclone

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"time"
)

// LogLine represents one parsed line from an rclone JSON log file.
type LogLine struct {
	Time       time.Time
	Level      string
	Msg        string
	Object     string
	ObjectType string
	Size       int64
	Source     string
	Stats      *Stats
	NonJSON    bool
}

// ParseLine parses one rclone JSON log line without panicking or returning errors.
func ParseLine(b []byte) LogLine {
	b = bytes.TrimSuffix(b, []byte{'\r'})
	b = bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
	if len(bytes.TrimSpace(b)) == 0 {
		return LogLine{}
	}
	if len(b) > MaxLogLineBytes {
		return LogLine{NonJSON: true, Msg: string(b[:MaxLogLineBytes])}
	}
	trimmed := bytes.TrimLeft(b, " \t")
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return LogLine{NonJSON: true, Msg: string(b)}
	}

	var raw struct {
		Time       string          `json:"time"`
		Level      string          `json:"level"`
		Msg        string          `json:"msg"`
		Object     string          `json:"object"`
		ObjectType string          `json:"objectType"`
		Size       json.Number     `json:"size"`
		Source     string          `json:"source"`
		Stats      json.RawMessage `json:"stats"`
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return LogLine{NonJSON: true, Msg: string(b)}
	}

	out := LogLine{
		Level:      strings.ToLower(raw.Level),
		Msg:        raw.Msg,
		Object:     raw.Object,
		ObjectType: raw.ObjectType,
		Size:       parseInt64Number(raw.Size),
		Source:     raw.Source,
	}
	if raw.Time != "" {
		if t, err := time.Parse(time.RFC3339Nano, raw.Time); err == nil {
			out.Time = t
		}
	}
	if len(raw.Stats) > 0 && string(raw.Stats) != "null" {
		out.Stats = parseStats(raw.Stats)
	}
	return out
}

func parseInt64Number(n json.Number) int64 {
	s := strings.TrimSpace(string(n))
	if s == "" {
		return 0
	}
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v
	}
	if f, err := strconv.ParseFloat(s, 64); err == nil {
		return int64(f)
	}
	return 0
}

func parseStats(raw json.RawMessage) *Stats {
	var rs struct {
		Bytes          json.Number     `json:"bytes"`
		Checks         json.Number     `json:"checks"`
		Deletes        json.Number     `json:"deletes"`
		DeletedDirs    json.Number     `json:"deletedDirs"`
		Errors         json.Number     `json:"errors"`
		Listed         json.Number     `json:"listed"`
		Renames        json.Number     `json:"renames"`
		TotalBytes     json.Number     `json:"totalBytes"`
		TotalChecks    json.Number     `json:"totalChecks"`
		TotalTransfers json.Number     `json:"totalTransfers"`
		Transfers      json.Number     `json:"transfers"`
		Transferring   json.RawMessage `json:"transferring"`
		FatalError     bool            `json:"fatalError"`
		RetryError     bool            `json:"retryError"`
		ElapsedTime    float64         `json:"elapsedTime"`
	}
	if err := json.Unmarshal(raw, &rs); err != nil {
		return nil
	}
	st := &Stats{
		Bytes:          parseInt64Number(rs.Bytes),
		Checks:         parseInt64Number(rs.Checks),
		Deletes:        parseInt64Number(rs.Deletes),
		DeletedDirs:    parseInt64Number(rs.DeletedDirs),
		Errors:         parseInt64Number(rs.Errors),
		Listed:         parseInt64Number(rs.Listed),
		Renames:        parseInt64Number(rs.Renames),
		TotalBytes:     parseInt64Number(rs.TotalBytes),
		TotalChecks:    parseInt64Number(rs.TotalChecks),
		TotalTransfers: parseInt64Number(rs.TotalTransfers),
		Transfers:      parseInt64Number(rs.Transfers),
		FatalError:     rs.FatalError,
		RetryError:     rs.RetryError,
		ElapsedTime:    rs.ElapsedTime,
	}
	if len(rs.Transferring) > 0 {
		var arr []json.RawMessage
		if json.Unmarshal(rs.Transferring, &arr) == nil {
			st.Transferring = int64(len(arr))
		} else {
			var num json.Number
			if json.Unmarshal(rs.Transferring, &num) == nil {
				st.Transferring = parseInt64Number(num)
			}
		}
	}
	return st
}
