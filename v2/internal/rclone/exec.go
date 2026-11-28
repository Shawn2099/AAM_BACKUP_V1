package rclone

import "time"

// Result holds the outcome and parsed log data of one Tool.Run invocation.
type Result struct {
	Step            string
	Argv            []string
	EnvNames        []string
	SpawnErr        error
	SpawnStage      string
	Killed          string
	Exit            int
	StartedAt       time.Time
	EndedAt         time.Time
	Stats           *Stats
	Summary         Summary
	StderrLines     []string
	StdoutPath      string
	StdoutOffset    int64
	StdoutTruncated bool
	StderrTruncated bool
	LogPath         string
	CommandLogErr   error
}
